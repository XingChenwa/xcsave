// Package rawps5 implements the host's game-agnostic PS5 "Raw" savedata flow.
//
// Raw mode has no game modules and no game-format validation. It works only
// with the generic layout used by the host:
//
//	image-NNN/<leaf>/<relative path>
//
// BuildImportPack turns a decrypted GarlicSaves batch into an editable pack in
// that layout, ExtractPack unfolds a pack into a workspace directory for
// external editing, WritePack zips the workspace back into an edited pack,
// BuildUploadWorkspace prepares one image for the console encryption service,
// and VerifyUploadRoundTrip performs a lightweight check of the decrypted
// round trip. Game files are copied byte-for-byte and are never classified,
// skipped or rewritten (no ASAV/JSAV/chives rules).
//
// Safety limits shared by the package: archives may contain at most 4096
// entries and 1 GiB of uncompressed data, a single upload image/workspace may
// contain at most 512 MiB, and param.sfo files may be at most 1 MiB.
package rawps5

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"xcsavebeta/sfo"
)

const (
	maxArchiveFiles = 4096
	maxArchiveBytes = int64(1 << 30)           // 1 GiB for a batch, pack or returned archive
	maxImageBytes   = int64(512 * 1024 * 1024) // 512 MiB for one image/workspace
	maxSFOFileBytes = int64(1 << 20)           // 1 MiB for param.sfo
	maxImportImages = 1000                     // image-000 .. image-999
)

var (
	imagePrefixPattern = regexp.MustCompile(`^image-([0-9]{3})$`)
	accountHexPattern  = regexp.MustCompile(`^[0-9a-f]{16}$`)
)

// ImportResult summarizes a completed BuildImportPack call.
type ImportResult struct {
	// Files is the number of files written to the editable pack.
	Files int
}

// Workspace describes the single-image upload archive produced by
// BuildUploadWorkspace.
type Workspace struct {
	// Path is the output zip path passed to BuildUploadWorkspace.
	Path string
	// Account is the lower-case hex ACCOUNT_ID (16 characters) extracted from
	// the image's sce_sys/param.sfo.
	Account string
	// SHA256 is the lower-case hex SHA-256 digest of the output zip file.
	SHA256 string
	// Files lists the output zip member names in sorted order, for example
	// "sdimg_SAVEDATASARC0000/sce_sys/param.sfo".
	Files []string
}

// BuildImportPack converts a decrypted GarlicSaves batch zip into the editable
// pack layout image-NNN/<leaf>/....
//
// Member-to-image mapping follows the historical generic logic:
//   - A member's first path segment (its root) is matched against every
//     sourceNames[i] and against sourceNames[i] with a leading "sdimg_"
//     removed.
//   - With exactly one source, members whose root matches neither spelling are
//     still mapped to image-000, and the full member path becomes the relative
//     path beneath originalNames[0].
//   - With multiple sources, a member that matches no root is an error.
//   - A member whose root equals the matched source but that has no path below
//     the root is ignored.
//
// The output member is image-%03d/<originalNames[i]>/<relative>. All file
// bytes, including ASAV-like data, are preserved verbatim; no game filters or
// skips are applied. Directory entries are ignored. sourceNames and
// originalNames must have the same non-zero length (at most 1000 sources), and
// every name must be a safe single path segment.
//
// The batch may contain at most 4096 entries and 1 GiB of uncompressed data;
// unsafe member paths, symlinks, duplicate paths and oversized members are
// rejected. The pack is written atomically (temporary file plus rename) into a
// newly created parent directory and must contain at least one file.
func BuildImportPack(batchPath, outputPath string, sourceNames, originalNames []string) (ImportResult, error) {
	return buildImportPack(batchPath, outputPath, sourceNames, originalNames, false)
}

// BuildSingleSlotPack requires the selected image's own system metadata.
// Check it inside the atomic write so a failed import never appears in the library.
func BuildSingleSlotPack(batchPath, outputPath string, sourceNames, originalNames []string) (ImportResult, error) {
	if len(sourceNames) != 1 || len(originalNames) != 1 {
		return ImportResult{}, fmt.Errorf("单槽解密必须关联一个存档镜像")
	}
	return buildImportPack(batchPath, outputPath, sourceNames, originalNames, true)
}

func buildImportPack(batchPath, outputPath string, sourceNames, originalNames []string, requireSlotSFO bool) (ImportResult, error) {
	if len(sourceNames) == 0 || len(sourceNames) != len(originalNames) {
		return ImportResult{}, fmt.Errorf("解密批次与上传镜像数量不一致")
	}
	if len(sourceNames) > maxImportImages {
		return ImportResult{}, fmt.Errorf("上传镜像数量过多：%d（上限 %d）", len(sourceNames), maxImportImages)
	}
	for i := range sourceNames {
		if err := validateSafeSegment(sourceNames[i], "上传镜像名称"); err != nil {
			return ImportResult{}, err
		}
		if err := validateSafeSegment(originalNames[i], "存档镜像目录名"); err != nil {
			return ImportResult{}, err
		}
	}

	reader, members, err := openZipMembers(batchPath)
	if err != nil {
		return ImportResult{}, fmt.Errorf("无法读取解密批次：%w", err)
	}
	defer reader.Close()

	var result ImportResult
	_, err = createAtomicZip(outputPath, func(writer *zip.Writer) error {
		hasSlotSFO := false
		// Track case-insensitive output files and every ancestor directory so
		// a mapped file can never also be a directory prefix of another file.
		seenFiles := make(map[string]struct{})
		seenDirs := make(map[string]struct{})
		var actualBytes int64

		for _, member := range members {
			if member.dir {
				continue
			}
			parts := member.parts
			root := parts[0]
			index := -1
			for i, source := range sourceNames {
				stripped := strings.TrimPrefix(source, "sdimg_")
				if root == source || root == stripped {
					index = i
					break
				}
			}
			if index < 0 && len(sourceNames) == 1 {
				index = 0
			}
			if index < 0 {
				return fmt.Errorf("解密批次无法映射到已上传的存档镜像：%s", member.name)
			}
			stripped := strings.TrimPrefix(sourceNames[index], "sdimg_")
			rootMatched := root == sourceNames[index] || root == stripped
			relative := member.name
			if rootMatched {
				relative = strings.Join(parts[1:], "/")
			}
			if relative == "" {
				continue
			}
			if requireSlotSFO && strings.EqualFold(relative, "sce_sys/param.sfo") {
				// Check that the service delivered the file. Its contents and all
				// other slot files belong to the editor, including unknown formats.
				if member.file.UncompressedSize64 == 0 || member.file.UncompressedSize64 > uint64(maxSFOFileBytes) {
					return fmt.Errorf("单槽解密返回的 %s/sce_sys/param.sfo 为空或超过大小限制，已保留原始备份", originalNames[0])
				}
				relative = "sce_sys/param.sfo"
				hasSlotSFO = true
			}
			outputName := fmt.Sprintf("image-%03d/%s/%s", index, originalNames[index], relative)
			lowerName := strings.ToLower(outputName)
			if _, exists := seenFiles[lowerName]; exists {
				return fmt.Errorf("解密批次映射后包含重复文件：%s", outputName)
			}
			if _, exists := seenDirs[lowerName]; exists {
				return fmt.Errorf("解密批次映射后路径冲突：%s", outputName)
			}
			for _, ancestor := range pathAncestors(lowerName) {
				if _, exists := seenFiles[ancestor]; exists {
					return fmt.Errorf("解密批次映射后路径冲突：%s", outputName)
				}
			}

			stream, openErr := member.file.Open()
			if openErr != nil {
				return fmt.Errorf("无法读取解密批次成员 %s：%w", member.name, openErr)
			}
			header := fileZipHeader(outputName, member.file.Modified, member.file.Mode())
			target, createErr := writer.CreateHeader(header)
			if createErr != nil {
				_ = stream.Close()
				return fmt.Errorf("无法写入导入存档包：%w", createErr)
			}
			remaining := maxArchiveBytes - actualBytes
			written, copyErr := io.Copy(target, io.LimitReader(stream, remaining+1))
			closeErr := stream.Close()
			if copyErr != nil {
				return fmt.Errorf("无法读取解密批次成员 %s：%w", member.name, copyErr)
			}
			if closeErr != nil {
				return fmt.Errorf("无法读取解密批次成员 %s：%w", member.name, closeErr)
			}
			if written > remaining {
				return fmt.Errorf("解密批次解压后过大（上限 %d 字节）", maxArchiveBytes)
			}
			actualBytes += written
			if uint64(written) != member.file.UncompressedSize64 {
				return fmt.Errorf("解密批次成员大小不一致：%s", member.name)
			}

			seenFiles[lowerName] = struct{}{}
			for _, ancestor := range pathAncestors(lowerName) {
				seenDirs[ancestor] = struct{}{}
			}
			result.Files++
		}
		if requireSlotSFO && !hasSlotSFO {
			return fmt.Errorf("单槽解密结果缺少 %s/sce_sys/param.sfo，已保留原始加密备份。请检查存档服务后重试", originalNames[0])
		}
		if result.Files == 0 {
			return fmt.Errorf("解密批次为空")
		}
		return nil
	})
	if err != nil {
		return ImportResult{}, err
	}
	return result, nil
}

// ExtractPack extracts an editable pack zip into workspaceDir.
//
// Every member must live under a top-level image-NNN directory; files must be
// located at image-NNN/<leaf>/<relative>, with only one leaf per image.
// Directory entries are validated and otherwise ignored (parent directories are
// created as needed). Unknown top-level entries, unsafe paths, symlinks,
// special files, duplicate members and oversized archives are rejected before
// the workspace is touched.
//
// workspaceDir is created if it does not exist. Existing regular files are
// overwritten atomically one file at a time (temporary file in the destination
// directory plus rename); unrelated files already in the workspace are left in
// place. If a destination path component or target is an existing symlink, or
// a non-directory stands where a directory is required, extraction stops with
// an error instead of following it. File contents, permission bits and
// best-effort modification times from the archive are preserved. At least one
// regular file must be extracted.
func ExtractPack(packPath, workspaceDir string) error {
	if packPath == "" {
		return fmt.Errorf("存档包路径为空")
	}
	if workspaceDir == "" {
		return fmt.Errorf("工作区目录为空")
	}
	reader, members, err := openZipMembers(packPath)
	if err != nil {
		return fmt.Errorf("无法读取存档包：%w", err)
	}
	defer reader.Close()

	// Preflight the whole archive before creating or modifying anything in the
	// workspace, so malformed layouts cannot leave a partially extracted tree.
	leaves := make(map[string]string)
	files := make([]zipMember, 0, len(members))
	for _, member := range members {
		if len(member.parts) == 0 {
			return fmt.Errorf("存档包包含无效路径：%s", member.name)
		}
		if !imagePrefixPattern.MatchString(member.parts[0]) {
			return fmt.Errorf("存档包包含未知目录：%s", member.parts[0])
		}
		if member.dir {
			continue
		}
		if len(member.parts) < 3 {
			return fmt.Errorf("存档镜像目录结构无效：%s", member.name)
		}
		leaf := member.parts[1]
		if existing, ok := leaves[member.parts[0]]; ok && existing != leaf {
			return fmt.Errorf("存档镜像包含多个根目录：%s", member.parts[0])
		}
		leaves[member.parts[0]] = leaf
		files = append(files, member)
	}
	if len(files) == 0 {
		return fmt.Errorf("存档包为空")
	}

	if err := ensureWorkspaceRoot(workspaceDir); err != nil {
		return err
	}
	var extractedBytes int64
	for _, member := range files {
		parent, err := ensureDirectoryPath(workspaceDir, member.parts[:len(member.parts)-1])
		if err != nil {
			return err
		}
		remaining := maxArchiveBytes - extractedBytes
		written, err := extractMemberToFile(member, parent, member.parts[len(member.parts)-1], remaining)
		if err != nil {
			return err
		}
		extractedBytes += written
	}
	return nil
}

// WritePack zips the image-NNN trees of workspaceDir into outputZip.
//
// Only paths whose first segment matches image-NNN (exactly three digits) are
// included, and files must live at image-NNN/<leaf>/<relative>; one image may
// contain only one leaf. Top-level workspace.json, dot-prefixed hidden files
// and directories (including .xcsave* leftovers and .git), and every other
// top-level entry that is not an image-NNN directory are skipped. Hidden
// entries inside image trees are skipped as well. Symlinks and other special
// files anywhere in the walked tree are rejected rather than followed or
// archived.
//
// Entries are sorted by slash path for deterministic output, and permission
// bits and modification times are preserved. outputZip itself is never included
// if it happens to live inside the workspace. The archive is written atomically
// and must contain at least one file. At most 4096 files and 1 GiB in total are
// allowed.
func WritePack(workspaceDir, outputZip string) error {
	if workspaceDir == "" {
		return fmt.Errorf("工作区目录为空")
	}
	if outputZip == "" {
		return fmt.Errorf("输出路径为空")
	}
	rootInfo, err := os.Lstat(workspaceDir)
	if err != nil {
		return fmt.Errorf("无法读取工作区目录：%w", err)
	}
	if rootInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("工作区目录不能是符号链接：%s", workspaceDir)
	}
	if !rootInfo.IsDir() {
		return fmt.Errorf("工作区路径不是目录：%s", workspaceDir)
	}

	absOutput := ""
	if absolute, absErr := filepath.Abs(outputZip); absErr == nil {
		absOutput = filepath.Clean(absolute)
	}

	type packFile struct {
		rel     string
		abs     string
		size    int64
		mode    fs.FileMode
		modTime time.Time
	}
	var files []packFile
	seen := make(map[string]struct{})
	leaves := make(map[string]string)
	var totalBytes int64

	walkErr := filepath.WalkDir(workspaceDir, func(current string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if current == workspaceDir {
			return nil
		}
		relPath, relErr := filepath.Rel(workspaceDir, current)
		if relErr != nil {
			return relErr
		}
		slashRel := filepath.ToSlash(relPath)
		parts := strings.Split(slashRel, "/")
		for _, part := range parts {
			if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "\\:\x00") {
				return fmt.Errorf("工作区包含无效路径：%s", slashRel)
			}
		}

		info, infoErr := entry.Info()
		if infoErr != nil {
			return fmt.Errorf("无法读取工作区条目 %s：%w", slashRel, infoErr)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("工作区包含符号链接：%s", slashRel)
		}
		isDir := info.IsDir()
		hidden := false
		for _, part := range parts {
			if strings.HasPrefix(part, ".") {
				hidden = true
				break
			}
		}
		if hidden {
			if isDir {
				return fs.SkipDir
			}
			return nil
		}
		if len(parts) == 1 && parts[0] == "workspace.json" {
			if isDir {
				return fs.SkipDir
			}
			return nil
		}
		if !imagePrefixPattern.MatchString(parts[0]) {
			if isDir {
				return fs.SkipDir
			}
			return nil
		}
		if absCurrent, absErr := filepath.Abs(current); absErr == nil {
			if sameCleanPath(filepath.Clean(absCurrent), absOutput) {
				if isDir {
					return fs.SkipDir
				}
				return nil
			}
		}
		if isDir {
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("工作区包含不支持的文件类型：%s", slashRel)
		}
		if len(parts) < 3 {
			return fmt.Errorf("镜像目录结构无效：%s", slashRel)
		}
		leaf := parts[1]
		if existing, ok := leaves[parts[0]]; ok && existing != leaf {
			return fmt.Errorf("存档镜像包含多个根目录：%s", parts[0])
		}
		leaves[parts[0]] = leaf
		lowerName := strings.ToLower(slashRel)
		if _, duplicate := seen[lowerName]; duplicate {
			return fmt.Errorf("工作区包含重复文件：%s", slashRel)
		}
		seen[lowerName] = struct{}{}
		if len(files) >= maxArchiveFiles {
			return fmt.Errorf("工作区文件过多（上限 %d）", maxArchiveFiles)
		}
		size := info.Size()
		if size < 0 || size > maxArchiveBytes || totalBytes > maxArchiveBytes-size {
			return fmt.Errorf("工作区内容过大（上限 %d 字节）", maxArchiveBytes)
		}
		totalBytes += size
		files = append(files, packFile{
			rel:     slashRel,
			abs:     current,
			size:    size,
			mode:    info.Mode(),
			modTime: info.ModTime(),
		})
		return nil
	})
	if walkErr != nil {
		return walkErr
	}
	if len(files) == 0 {
		return fmt.Errorf("工作区中没有可打包的存档镜像文件")
	}
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })

	_, err = createAtomicZip(outputZip, func(writer *zip.Writer) error {
		var copiedBytes int64
		for _, file := range files {
			stream, openErr := os.Open(file.abs)
			if openErr != nil {
				return fmt.Errorf("无法读取工作区文件 %s：%w", file.rel, openErr)
			}
			info, statErr := stream.Stat()
			if statErr != nil {
				_ = stream.Close()
				return fmt.Errorf("无法读取工作区文件 %s：%w", file.rel, statErr)
			}
			if !info.Mode().IsRegular() {
				_ = stream.Close()
				return fmt.Errorf("工作区文件类型发生变化：%s", file.rel)
			}
			header := fileZipHeader(file.rel, file.modTime, file.mode)
			target, createErr := writer.CreateHeader(header)
			if createErr != nil {
				_ = stream.Close()
				return fmt.Errorf("无法写入存档包：%w", createErr)
			}
			remaining := maxArchiveBytes - copiedBytes
			written, copyErr := io.Copy(target, io.LimitReader(stream, remaining+1))
			closeErr := stream.Close()
			if copyErr != nil {
				return fmt.Errorf("无法读取工作区文件 %s：%w", file.rel, copyErr)
			}
			if closeErr != nil {
				return fmt.Errorf("无法读取工作区文件 %s：%w", file.rel, closeErr)
			}
			if written > remaining {
				return fmt.Errorf("工作区内容过大（上限 %d 字节）", maxArchiveBytes)
			}
			copiedBytes += written
			if written != file.size {
				return fmt.Errorf("工作区文件在打包过程中发生变化：%s", file.rel)
			}
		}
		return nil
	})
	return err
}

// BuildUploadWorkspace prepares one savedata image from an edited pack for the
// console encryption service (GarlicSaves).
//
// It selects the members of editedPackPath whose first two path segments are
// prefix and leaf (prefix must be image-NNN), rejects a different leaf under
// the same prefix, and writes a zip whose members are <leaf>/<relative>.
// sce_sys/param.sfo must be present in the selected image; it is parsed with
// xcsavebeta/sfo and must contain a valid 8-byte, non-zero ACCOUNT_ID. When
// expectedAccount is non-empty it is normalised to lower-case hex and the SFO
// account must equal it either in file order or with its 8 bytes reversed (the
// console metadata byte order).
//
// Paths and symlinks are validated across the whole edited pack. The selected
// image is limited to 512 MiB, the pack to 4096 entries and 1 GiB declared.
// The output is written atomically only after the account checks pass, and
// SHA256 is computed over the exact bytes written. Files lists the sorted
// output member names.
func BuildUploadWorkspace(editedPackPath, prefix, leaf, outputPath, expectedAccount string) (Workspace, error) {
	if editedPackPath == "" {
		return Workspace{}, fmt.Errorf("编辑后的存档包路径为空")
	}
	if outputPath == "" {
		return Workspace{}, fmt.Errorf("输出路径为空")
	}
	if !imagePrefixPattern.MatchString(prefix) {
		return Workspace{}, fmt.Errorf("镜像前缀无效：%q", prefix)
	}
	if err := validateSafeSegment(leaf, "存档镜像目录名"); err != nil {
		return Workspace{}, err
	}
	expected := normalizeAccount(expectedAccount)
	if expected != "" && !accountHexPattern.MatchString(expected) {
		return Workspace{}, fmt.Errorf("期望的存档账号格式无效")
	}

	reader, members, err := openZipMembers(editedPackPath)
	if err != nil {
		return Workspace{}, fmt.Errorf("无法读取编辑后的存档包：%w", err)
	}
	defer reader.Close()

	type selectedMember struct {
		member     zipMember
		outputName string
		isSFO      bool
	}
	selected := make([]selectedMember, 0, len(members))
	var declaredSelected uint64
	sfoIndex := -1
	for _, member := range members {
		if member.dir || member.parts[0] != prefix {
			continue
		}
		if len(member.parts) < 3 {
			return Workspace{}, fmt.Errorf("存档镜像目录结构无效：%s", member.name)
		}
		if member.parts[1] != leaf {
			return Workspace{}, fmt.Errorf("存档镜像目录与下载记录不一致：%s", prefix)
		}
		relative := strings.Join(member.parts[2:], "/")
		isSFO := strings.EqualFold(relative, "sce_sys/param.sfo")
		if isSFO && sfoIndex >= 0 {
			return Workspace{}, fmt.Errorf("存档镜像包含多个 param.sfo")
		}
		size := member.file.UncompressedSize64
		if size > uint64(maxImageBytes) || declaredSelected > uint64(maxImageBytes)-size {
			return Workspace{}, fmt.Errorf("上传工作区过大（上限 %d 字节）", maxImageBytes)
		}
		declaredSelected += size
		if isSFO {
			sfoIndex = len(selected)
		}
		selected = append(selected, selectedMember{
			member:     member,
			outputName: leaf + "/" + relative,
			isSFO:      isSFO,
		})
	}
	if len(selected) == 0 {
		return Workspace{}, fmt.Errorf("编辑后的存档中找不到镜像 %s", prefix)
	}

	// Locate and validate the account metadata before creating the output file.
	if sfoIndex < 0 {
		return Workspace{}, fmt.Errorf("存档镜像缺少账号信息（sce_sys/param.sfo）")
	}
	sfoRaw, readErr := readZipMemberLimited(selected[sfoIndex].member, maxSFOFileBytes)
	if readErr != nil {
		return Workspace{}, fmt.Errorf("无法读取账号信息：%w", readErr)
	}
	parsed, parseErr := sfo.Parse(sfoRaw)
	if parseErr != nil {
		return Workspace{}, fmt.Errorf("无法解析存档账号信息：%w", parseErr)
	}
	account := parsed.AccountID()
	if account == "" {
		return Workspace{}, fmt.Errorf("param.sfo 中缺少有效的 ACCOUNT_ID")
	}
	if expected != "" && !accountsMatch(account, expected) {
		return Workspace{}, fmt.Errorf("存档账号与下载记录不一致")
	}

	files := make([]string, 0, len(selected))
	sha, err := createAtomicZip(outputPath, func(writer *zip.Writer) error {
		var writtenBytes int64
		for _, item := range selected {
			header := fileZipHeader(item.outputName, item.member.file.Modified, item.member.file.Mode())
			target, createErr := writer.CreateHeader(header)
			if createErr != nil {
				return fmt.Errorf("无法写入上传工作区：%w", createErr)
			}
			var written int64
			if item.isSFO {
				n, writeErr := target.Write(sfoRaw)
				if writeErr != nil {
					return fmt.Errorf("无法写入上传工作区：%w", writeErr)
				}
				written = int64(n)
			} else {
				stream, openErr := item.member.file.Open()
				if openErr != nil {
					return fmt.Errorf("无法读取编辑后的存档成员 %s：%w", item.member.name, openErr)
				}
				remaining := maxImageBytes - writtenBytes
				copied, copyErr := io.Copy(target, io.LimitReader(stream, remaining+1))
				closeErr := stream.Close()
				if copyErr != nil {
					return fmt.Errorf("无法读取编辑后的存档成员 %s：%w", item.member.name, copyErr)
				}
				if closeErr != nil {
					return fmt.Errorf("无法读取编辑后的存档成员 %s：%w", item.member.name, closeErr)
				}
				if copied > remaining {
					return fmt.Errorf("上传工作区过大（上限 %d 字节）", maxImageBytes)
				}
				if uint64(copied) != item.member.file.UncompressedSize64 {
					return fmt.Errorf("编辑后的存档成员大小不一致：%s", item.member.name)
				}
				written = copied
			}
			writtenBytes += written
			if writtenBytes > maxImageBytes {
				return fmt.Errorf("上传工作区过大（上限 %d 字节）", maxImageBytes)
			}
			files = append(files, item.outputName)
		}
		return nil
	})
	if err != nil {
		return Workspace{}, err
	}
	sort.Strings(files)
	return Workspace{
		Path:    outputPath,
		Account: account,
		SHA256:  sha,
		Files:   files,
	}, nil
}

// VerifyUploadRoundTrip performs a lightweight, game-agnostic check of the
// image that GarlicSaves decrypted after re-encrypting the submitted workspace.
//
// Both archives are opened and validated for unsafe paths, symlinks, duplicate
// names and size limits. The returned archive must contain at least one regular
// file. If the submitted workspace exposes a sce_sys/param.sfo with a valid
// ACCOUNT_ID and the returned archive also contains a param.sfo (located by
// preference: <leaf>/sce_sys/param.sfo, any */sce_sys/param.sfo, then any
// basename param.sfo), the returned ACCOUNT_ID must match the submitted one in
// file order or with its 8 bytes reversed. A returned archive without any
// param.sfo is accepted.
//
// The check deliberately does not compare file contents or enforce any game
// format rules (ASAV/JSAV/chives/etc.): console encryption may legitimately
// transform game files. A workspace whose param.sfo is missing, unreadable as
// an SFO, or has no valid ACCOUNT_ID has no account to compare and is not
// required to be non-empty; only archive safety is checked for it.
func VerifyUploadRoundTrip(workspacePath, returnedZipPath, leaf string) error {
	if workspacePath == "" {
		return fmt.Errorf("上传工作区路径为空")
	}
	if returnedZipPath == "" {
		return fmt.Errorf("返回的存档路径为空")
	}
	workspaceReader, workspaceMembers, err := openZipMembers(workspacePath)
	if err != nil {
		return fmt.Errorf("无法读取上传工作区：%w", err)
	}
	defer workspaceReader.Close()
	returnedReader, returnedMembers, err := openZipMembers(returnedZipPath)
	if err != nil {
		return fmt.Errorf("无法读取返回的存档：%w", err)
	}
	defer returnedReader.Close()

	returnedFiles := 0
	for _, member := range returnedMembers {
		if !member.dir {
			returnedFiles++
		}
	}
	if returnedFiles == 0 {
		return fmt.Errorf("返回的存档为空")
	}

	submittedSFO, err := findParamSFO(workspaceMembers, leaf)
	if err != nil {
		return fmt.Errorf("上传工作区无效：%w", err)
	}
	submittedAccount := ""
	if submittedSFO != nil {
		raw, readErr := readZipMemberLimited(*submittedSFO, maxSFOFileBytes)
		if readErr != nil {
			return fmt.Errorf("无法读取上传工作区的 param.sfo：%w", readErr)
		}
		if parsed, parseErr := sfo.Parse(raw); parseErr == nil {
			submittedAccount = parsed.AccountID()
		}
	}
	if submittedAccount == "" {
		return nil
	}

	returnedSFO, err := findParamSFO(returnedMembers, leaf)
	if err != nil {
		return fmt.Errorf("返回的存档无效：%w", err)
	}
	if returnedSFO == nil {
		return nil
	}
	raw, err := readZipMemberLimited(*returnedSFO, maxSFOFileBytes)
	if err != nil {
		return fmt.Errorf("无法读取返回的 param.sfo：%w", err)
	}
	parsed, err := sfo.Parse(raw)
	if err != nil {
		return fmt.Errorf("返回的 param.sfo 无法解析：%w", err)
	}
	returnedAccount := parsed.AccountID()
	if returnedAccount == "" {
		return fmt.Errorf("返回的 param.sfo 缺少有效的 ACCOUNT_ID")
	}
	if !accountsMatch(returnedAccount, submittedAccount) {
		return fmt.Errorf("返回的存档账号与提交的工作区不一致")
	}
	return nil
}

// zipMember is one validated entry from a zip archive.
type zipMember struct {
	file  *zip.File
	name  string
	parts []string
	dir   bool
}

// openZipMembers opens path and validates every central-directory entry
// without decompressing it. The caller must close the returned reader.
//
// Validation rejects unsafe member names (absolute paths, backslashes, colons,
// NULs, empty/"."/".." segments, trailing slashes on non-directories),
// symlinks and special file types, duplicate names (case-insensitively, with a
// trailing slash ignored), more than 4096 entries and more than 1 GiB of
// declared uncompressed data.
func openZipMembers(zipPath string) (*zip.ReadCloser, []zipMember, error) {
	if zipPath == "" {
		return nil, nil, fmt.Errorf("压缩包路径为空")
	}
	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, nil, fmt.Errorf("无法打开压缩包：%w", err)
	}
	if len(reader.File) > maxArchiveFiles {
		_ = reader.Close()
		return nil, nil, fmt.Errorf("压缩包文件过多：%d（上限 %d）", len(reader.File), maxArchiveFiles)
	}
	seen := make(map[string]struct{}, len(reader.File))
	members := make([]zipMember, 0, len(reader.File))
	var declared uint64
	for _, entry := range reader.File {
		parts, isDir, inspectErr := inspectZipEntry(entry)
		if inspectErr != nil {
			_ = reader.Close()
			return nil, nil, inspectErr
		}
		key := strings.ToLower(strings.TrimSuffix(entry.Name, "/"))
		if _, duplicate := seen[key]; duplicate {
			_ = reader.Close()
			return nil, nil, fmt.Errorf("压缩包包含重复路径：%s", entry.Name)
		}
		seen[key] = struct{}{}
		size := entry.UncompressedSize64
		if size > uint64(maxArchiveBytes) || declared > uint64(maxArchiveBytes)-size {
			_ = reader.Close()
			return nil, nil, fmt.Errorf("压缩包解压后过大（上限 %d 字节）", maxArchiveBytes)
		}
		declared += size
		members = append(members, zipMember{
			file:  entry,
			name:  entry.Name,
			parts: parts,
			dir:   isDir,
		})
	}
	return reader, members, nil
}

// inspectZipEntry validates a single zip entry's type and member path.
func inspectZipEntry(entry *zip.File) ([]string, bool, error) {
	mode := entry.FileInfo().Mode()
	if mode&os.ModeSymlink != 0 {
		return nil, false, fmt.Errorf("压缩包包含符号链接：%s", entry.Name)
	}
	isDir := mode.IsDir()
	parts, trailingSlash, err := splitSafeZipPath(entry.Name)
	if err != nil {
		return nil, false, err
	}
	if trailingSlash && !isDir {
		return nil, false, fmt.Errorf("压缩包包含无效路径：%q", entry.Name)
	}
	if isDir {
		if mode&os.ModeType != os.ModeDir {
			return nil, false, fmt.Errorf("压缩包包含不支持的文件类型：%s", entry.Name)
		}
		return parts, true, nil
	}
	if mode&os.ModeType != 0 {
		return nil, false, fmt.Errorf("压缩包包含不支持的文件类型：%s", entry.Name)
	}
	return parts, false, nil
}

// splitSafeZipPath validates a zip member name and returns its slash-separated
// segments plus whether it ended with a slash. Absolute names, drive letters or
// stream colons, backslashes, NUL bytes, empty segments and "." / ".." are
// rejected. The returned parts never include the trailing directory slash.
func splitSafeZipPath(name string) ([]string, bool, error) {
	if name == "" {
		return nil, false, fmt.Errorf("压缩包包含无效路径：空路径")
	}
	if strings.HasPrefix(name, "/") || strings.Contains(name, `\`) ||
		strings.Contains(name, ":") || strings.IndexByte(name, 0) >= 0 {
		return nil, false, fmt.Errorf("压缩包包含无效路径：%q", name)
	}
	trailingSlash := strings.HasSuffix(name, "/")
	trimmed := name
	if trailingSlash {
		trimmed = strings.TrimSuffix(name, "/")
	}
	if trimmed == "" {
		return nil, false, fmt.Errorf("压缩包包含无效路径：%q", name)
	}
	parts := strings.Split(trimmed, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return nil, false, fmt.Errorf("压缩包包含无效路径：%q", name)
		}
	}
	return parts, trailingSlash, nil
}

// validateSafeSegment checks a name that will be used as a single path element
// in an output archive or workspace.
func validateSafeSegment(value, what string) error {
	if value == "" || value == "." || value == ".." || strings.ContainsAny(value, "/\\:\x00") {
		return fmt.Errorf("%s无效：%q", what, value)
	}
	return nil
}

// readZipMemberLimited decompresses one member and returns its bytes. It
// rejects members whose declared or actual size exceeds limit, and members
// whose actual size differs from the central-directory size.
func readZipMemberLimited(member zipMember, limit int64) ([]byte, error) {
	if member.dir {
		return nil, fmt.Errorf("压缩包成员不是文件：%s", member.name)
	}
	if limit < 0 {
		limit = 0
	}
	if member.file.UncompressedSize64 > uint64(limit) {
		return nil, fmt.Errorf("压缩包成员过大：%s", member.name)
	}
	stream, err := member.file.Open()
	if err != nil {
		return nil, fmt.Errorf("无法读取压缩包成员 %s：%w", member.name, err)
	}
	defer stream.Close()
	data, err := io.ReadAll(io.LimitReader(stream, limit+1))
	if err != nil {
		return nil, fmt.Errorf("无法读取压缩包成员 %s：%w", member.name, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("压缩包成员过大：%s", member.name)
	}
	if uint64(len(data)) != member.file.UncompressedSize64 {
		return nil, fmt.Errorf("压缩包成员大小不一致：%s", member.name)
	}
	return data, nil
}

// extractMemberToFile writes one archive member to parentDir/targetName using a
// temporary file in parentDir, then renames it into place. limit is the number
// of bytes still available in the archive byte budget.
func extractMemberToFile(member zipMember, parentDir, targetName string, limit int64) (int64, error) {
	target := filepath.Join(parentDir, targetName)
	if info, err := os.Lstat(target); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return 0, fmt.Errorf("工作区包含冲突的符号链接：%s", target)
		}
		if !info.Mode().IsRegular() {
			return 0, fmt.Errorf("工作区目标路径不是普通文件：%s", target)
		}
	} else if !os.IsNotExist(err) {
		return 0, fmt.Errorf("无法检查工作区目标 %s：%w", target, err)
	}

	stream, err := member.file.Open()
	if err != nil {
		return 0, fmt.Errorf("无法读取存档成员 %s：%w", member.name, err)
	}
	defer stream.Close()
	temporary, err := os.CreateTemp(parentDir, ".xcsave-extract-*")
	if err != nil {
		return 0, fmt.Errorf("无法写入工作区：%w", err)
	}
	temporaryName := temporary.Name()
	success := false
	defer func() {
		_ = temporary.Close()
		if !success {
			_ = os.Remove(temporaryName)
		}
	}()

	written, copyErr := io.Copy(temporary, io.LimitReader(stream, limit+1))
	if copyErr != nil {
		return 0, fmt.Errorf("无法解压存档成员 %s：%w", member.name, copyErr)
	}
	if written > limit {
		return 0, fmt.Errorf("存档包解压后过大（上限 %d 字节）", maxArchiveBytes)
	}
	if uint64(written) != member.file.UncompressedSize64 {
		return 0, fmt.Errorf("存档成员大小不一致：%s", member.name)
	}
	if closeErr := temporary.Close(); closeErr != nil {
		return 0, fmt.Errorf("无法写入工作区：%w", closeErr)
	}
	if !member.file.Modified.IsZero() {
		_ = os.Chtimes(temporaryName, member.file.Modified, member.file.Modified)
	}
	if chmodErr := os.Chmod(temporaryName, filePerm(member.file.Mode())); chmodErr != nil {
		return 0, fmt.Errorf("无法设置工作区文件权限：%w", chmodErr)
	}
	if renameErr := os.Rename(temporaryName, target); renameErr != nil {
		return 0, fmt.Errorf("无法写入工作区文件 %s：%w", target, renameErr)
	}
	success = true
	return written, nil
}

// ensureWorkspaceRoot creates workspaceDir when necessary and verifies that it
// is a real directory (not a symlink).
func ensureWorkspaceRoot(workspaceDir string) error {
	info, err := os.Lstat(workspaceDir)
	if os.IsNotExist(err) {
		if mkErr := os.MkdirAll(workspaceDir, 0o700); mkErr != nil {
			return fmt.Errorf("无法创建工作区目录：%w", mkErr)
		}
		info, err = os.Lstat(workspaceDir)
	}
	if err != nil {
		return fmt.Errorf("无法检查工作区目录：%w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("工作区目录不能是符号链接：%s", workspaceDir)
	}
	if !info.IsDir() {
		return fmt.Errorf("工作区路径不是目录：%s", workspaceDir)
	}
	return nil
}

// ensureDirectoryPath walks the given relative path segments under root,
// creating directories as needed while refusing to traverse symlinks or
// non-directory components. It returns the final directory path.
func ensureDirectoryPath(root string, parts []string) (string, error) {
	current := root
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "/\\:\x00") {
			return "", fmt.Errorf("工作区路径无效：%q", part)
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		switch {
		case err == nil:
			if info.Mode()&os.ModeSymlink != 0 {
				return "", fmt.Errorf("工作区包含冲突的符号链接：%s", current)
			}
			if !info.IsDir() {
				return "", fmt.Errorf("工作区路径不是目录：%s", current)
			}
		case os.IsNotExist(err):
			if mkErr := os.Mkdir(current, 0o700); mkErr != nil {
				if !os.IsExist(mkErr) {
					return "", fmt.Errorf("无法创建工作区目录 %s：%w", current, mkErr)
				}
				info, statErr := os.Lstat(current)
				if statErr != nil {
					return "", fmt.Errorf("无法检查工作区目录 %s：%w", current, statErr)
				}
				if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
					return "", fmt.Errorf("工作区路径不是目录：%s", current)
				}
			}
		default:
			return "", fmt.Errorf("无法检查工作区路径 %s：%w", current, err)
		}
	}
	return current, nil
}

// createAtomicZip writes a zip via temporary file in outputPath's directory and
// renames it into place only after the callback and zip finalisation succeed.
// It returns the lower-case hex SHA-256 of the written zip bytes.
func createAtomicZip(outputPath string, write func(*zip.Writer) error) (string, error) {
	if outputPath == "" {
		return "", fmt.Errorf("输出路径为空")
	}
	directory := filepath.Dir(outputPath)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return "", fmt.Errorf("无法创建输出目录：%w", err)
	}
	temporary, err := os.CreateTemp(directory, ".xcsave-raw-*")
	if err != nil {
		return "", fmt.Errorf("无法创建临时文件：%w", err)
	}
	temporaryName := temporary.Name()
	success := false
	defer func() {
		_ = temporary.Close()
		if !success {
			_ = os.Remove(temporaryName)
		}
	}()

	digest := sha256.New()
	writer := zip.NewWriter(io.MultiWriter(temporary, digest))
	if err := write(writer); err != nil {
		_ = writer.Close()
		return "", err
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("无法写入压缩包：%w", err)
	}
	if err := temporary.Close(); err != nil {
		return "", fmt.Errorf("无法写入压缩包：%w", err)
	}
	if err := os.Chmod(temporaryName, 0o600); err != nil {
		return "", fmt.Errorf("无法设置输出文件权限：%w", err)
	}
	if err := os.Rename(temporaryName, outputPath); err != nil {
		return "", fmt.Errorf("无法写入输出文件 %s：%w", outputPath, err)
	}
	success = true
	return hex.EncodeToString(digest.Sum(nil)), nil
}

// fileZipHeader builds a deflate member header preserving a normalised
// permission mode and, when supplied, the modification time.
func fileZipHeader(name string, modified time.Time, mode fs.FileMode) *zip.FileHeader {
	if modified.IsZero() {
		modified = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	header := &zip.FileHeader{
		Name:     name,
		Method:   zip.Deflate,
		Modified: modified,
	}
	header.SetMode(filePerm(mode))
	return header
}

// filePerm returns usable permission bits, falling back to 0644 for sources
// that carry no permission information.
func filePerm(mode fs.FileMode) fs.FileMode {
	perm := mode.Perm()
	if perm == 0 {
		return 0o644
	}
	return perm
}

// pathAncestors returns the slash-delimited ancestor prefixes of a lower-case
// slash path, excluding the path itself. For "a/b/c" it returns ["a", "a/b"].
func pathAncestors(slashPath string) []string {
	var result []string
	for i := 0; i < len(slashPath); i++ {
		if slashPath[i] == '/' {
			result = append(result, slashPath[:i])
		}
	}
	return result
}

// sameCleanPath compares two already-cleaned absolute paths, using
// case-insensitive comparison on Windows.
func sameCleanPath(left, right string) bool {
	if left == right {
		return true
	}
	return runtime.GOOS == "windows" && strings.EqualFold(left, right)
}

// normalizeAccount trims and lower-cases an account hex string.
func normalizeAccount(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

// reverseAccount reverses the 8 raw bytes of a 16-character hex account. It
// returns "" when account is not a valid 8-byte hex string.
func reverseAccount(account string) string {
	raw, err := hex.DecodeString(account)
	if err != nil || len(raw) != 8 {
		return ""
	}
	for left, right := 0, len(raw)-1; left < right; left, right = left+1, right-1 {
		raw[left], raw[right] = raw[right], raw[left]
	}
	return hex.EncodeToString(raw)
}

// accountsMatch reports whether two hex accounts are equal in file order or
// with one side byte-reversed.
func accountsMatch(account, expected string) bool {
	account = normalizeAccount(account)
	expected = normalizeAccount(expected)
	if account == "" || expected == "" {
		return false
	}
	return account == expected || reverseAccount(account) == expected
}

// findParamSFO locates the param.sfo member used for account checks.
//
// Candidates are tried in this order: leaf/sce_sys/param.sfo (case-insensitive),
// any member ending in /sce_sys/param.sfo (or exactly sce_sys/param.sfo), and
// finally any member whose basename is param.sfo. More than one candidate at
// the first matching level is an error; no candidate returns (nil, nil).
func findParamSFO(members []zipMember, leaf string) (*zipMember, error) {
	candidates := make([]int, 0, 1)
	collect := func(match func(lower string) bool) {
		candidates = candidates[:0]
		for i := range members {
			if members[i].dir {
				continue
			}
			if match(strings.ToLower(members[i].name)) {
				candidates = append(candidates, i)
			}
		}
	}
	if leaf != "" {
		exact := strings.ToLower(leaf) + "/sce_sys/param.sfo"
		collect(func(lower string) bool { return lower == exact })
		if len(candidates) > 0 {
			if len(candidates) > 1 {
				return nil, fmt.Errorf("压缩包包含多个 param.sfo")
			}
			return &members[candidates[0]], nil
		}
	}
	collect(func(lower string) bool {
		return lower == "sce_sys/param.sfo" || strings.HasSuffix(lower, "/sce_sys/param.sfo")
	})
	if len(candidates) > 1 {
		return nil, fmt.Errorf("压缩包包含多个 param.sfo")
	}
	if len(candidates) == 1 {
		return &members[candidates[0]], nil
	}
	collect(func(lower string) bool { return path.Base(lower) == "param.sfo" })
	if len(candidates) > 1 {
		return nil, fmt.Errorf("压缩包包含多个 param.sfo")
	}
	if len(candidates) == 1 {
		return &members[candidates[0]], nil
	}
	return nil, nil
}

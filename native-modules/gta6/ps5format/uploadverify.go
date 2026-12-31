package ps5format

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"
)

// verifyPS5UploadRoundTrip checks the separately decrypted image returned by
// GarlicSaves against the exact workspace that was submitted. It follows the
// reference Flutter verification:
//   - stories are expected to come back as game-native ASAV; they must
//     authenticate, decode back to the submitted JSAV, and keep their template
//     identity (slot name/title/etc. from the original chives.dat);
//   - chives.dat is expected to be updated to the returned ASAV, while
//     chives.json and non-identity SFO/icon metadata may change;
//   - param.sfo account/title/save-directory identity, keystone and other
//     non-metadata files must remain identical.
func verifyPS5UploadRoundTrip(workspacePath, returnedZipPath, leaf string) error {
	expectedFiles, err := readPS5UploadZipFiles(workspacePath)
	if err != nil {
		return fmt.Errorf("无法读取上传工作区：%v", err)
	}
	if len(expectedFiles) == 0 {
		return fmt.Errorf("上传工作区为空")
	}
	expectedNames := make([]string, 0, len(expectedFiles))
	for name := range expectedFiles {
		expectedNames = append(expectedNames, name)
	}
	sort.Strings(expectedNames)
	prefix := leaf + "/"
	expectedLower := make(map[string]string, len(expectedFiles))
	expectedRel := make(map[string]string, len(expectedFiles))
	for _, name := range expectedNames {
		lower := strings.ToLower(name)
		if _, exists := expectedLower[lower]; exists {
			return fmt.Errorf("上传工作区包含重复文件")
		}
		expectedLower[lower] = name
		if !strings.HasPrefix(name, prefix) {
			return fmt.Errorf("上传工作区包含异常的根目录：%s", name)
		}
		expectedRel[lower] = strings.TrimPrefix(name, prefix)
	}

	type sentStory struct {
		name     string
		relative string
		leaf     string
		jsav     []byte
		template []byte
	}
	var stories []sentStory
	storyByLeaf := make(map[string]sentStory)
	for _, name := range expectedNames {
		base := path.Base(name)
		if !asavStoryLeafPattern.MatchString(base) {
			continue
		}
		data := expectedFiles[name]
		if !bytes.HasPrefix(data, []byte("JSAV")) {
			return fmt.Errorf("%s：上传工作区中的故事文件不是 JSAV，当前 Go 上传仅支持 JSAV 工作区", base)
		}
		leafLower := strings.ToLower(base)
		if _, duplicate := storyByLeaf[leafLower]; duplicate {
			return fmt.Errorf("%s：上传工作区包含重复故事文件", base)
		}
		relative := expectedRel[strings.ToLower(name)]
		directory := path.Dir(relative)
		companionRel := "chives.dat"
		if directory != "." {
			companionRel = path.Join(directory, "chives.dat")
		}
		companionName, ok := expectedLower[strings.ToLower(prefix+companionRel)]
		if !ok {
			return fmt.Errorf("%s：缺少原始 chives.dat 模板", base)
		}
		companion := expectedFiles[companionName]
		templateName, template, err := unwrapSlayer(companion)
		if err != nil {
			return fmt.Errorf("%s：原始 chives.dat 无法读取（%v）", base, err)
		}
		if !strings.EqualFold(templateName, base) {
			return fmt.Errorf("%s：原始 chives.dat 指向了其他槽位", base)
		}
		if err := validateSentASAVTemplate(template, base); err != nil {
			return err
		}
		story := sentStory{
			name:     name,
			relative: relative,
			leaf:     base,
			jsav:     data,
			template: template,
		}
		stories = append(stories, story)
		storyByLeaf[leafLower] = story
	}
	if len(stories) == 0 {
		return fmt.Errorf("上传工作区中没有可校验的 JSAV 故事文件")
	}

	returnedFiles, err := readPS5UploadZipFiles(returnedZipPath)
	if err != nil {
		return fmt.Errorf("无法读取加密校验结果：%v", err)
	}
	if len(returnedFiles) == 0 {
		return fmt.Errorf("加密校验结果为空")
	}
	returnedLower := make(map[string]string, len(returnedFiles))
	returnedNames := make([]string, 0, len(returnedFiles))
	for name := range returnedFiles {
		returnedNames = append(returnedNames, name)
		lower := strings.ToLower(name)
		if _, duplicate := returnedLower[lower]; duplicate {
			return fmt.Errorf("加密校验结果包含重复文件")
		}
		returnedLower[lower] = name
	}
	sort.Strings(returnedNames)

	roots := make(map[string]string)
	for _, story := range stories {
		storyLower := strings.ToLower(story.relative)
		var candidates []string
		for _, name := range returnedNames {
			lower := strings.ToLower(name)
			if lower == storyLower || strings.HasSuffix(lower, "/"+storyLower) {
				candidates = append(candidates, name)
			}
		}
		if len(candidates) != 1 {
			return fmt.Errorf("%s：返回结果中缺少或包含重复的故事文件", story.leaf)
		}
		found := candidates[0]
		if len(found) < len(story.relative) {
			return fmt.Errorf("%s：返回的存档路径无效", story.leaf)
		}
		root := found[:len(found)-len(story.relative)]
		roots[strings.ToLower(root)] = root
		storyData := returnedFiles[found]

		directory, _ := splitUploadZipPath(found)
		companionPath := "chives.dat"
		if directory != "" {
			companionPath = directory + "/chives.dat"
		}
		companionName, hasCompanion := returnedLower[strings.ToLower(companionPath)]
		var native []byte
		switch {
		case bytes.HasPrefix(storyData, []byte("ASAV")):
			native = storyData
			if hasCompanion {
				companionNameValue, payload, err := unwrapSlayer(returnedFiles[companionName])
				if err != nil {
					return fmt.Errorf("%s：返回的 chives.dat 无法读取（%v）", story.leaf, err)
				}
				if !strings.EqualFold(companionNameValue, story.leaf) {
					return fmt.Errorf("%s：返回的 chives.dat 指向了其他槽位", story.leaf)
				}
				if !bytes.Equal(payload, storyData) {
					return fmt.Errorf("%s：返回的 chives.dat 与返回的 ASAV 不一致", story.leaf)
				}
			}
		case bytes.HasPrefix(storyData, []byte("JSAV")):
			if !hasCompanion {
				return fmt.Errorf("%s：返回的故事缺少 chives.dat 模板", story.leaf)
			}
			companionNameValue, payload, err := unwrapSlayer(returnedFiles[companionName])
			if err != nil {
				return fmt.Errorf("%s：返回的 chives.dat 无法读取（%v）", story.leaf, err)
			}
			if !strings.EqualFold(companionNameValue, story.leaf) {
				return fmt.Errorf("%s：返回的 chives.dat 指向了其他槽位", story.leaf)
			}
			decodedCompanion, err := asavDecode(payload)
			if err != nil || !bytes.Equal(decodedCompanion, storyData) {
				return fmt.Errorf("%s：返回的 JSAV 与 chives.dat 中的 ASAV 不一致", story.leaf)
			}
			native = payload
		default:
			return fmt.Errorf("%s：返回的故事既不是 ASAV 也不是 JSAV", story.leaf)
		}
		if err := validateReturnedASAVStory(native, story.leaf, story.template, story.jsav); err != nil {
			return err
		}
	}
	if len(roots) != 1 {
		return fmt.Errorf("返回的多个故事文件不在同一个工作区根目录下")
	}
	root := ""
	for _, value := range roots {
		root = value
	}

	for _, name := range expectedNames {
		base := path.Base(name)
		if asavStoryLeafPattern.MatchString(base) {
			continue
		}
		lowerName := strings.ToLower(name)
		if strings.HasSuffix(lowerName, "chives.dat") || strings.HasSuffix(lowerName, "chives.json") {
			continue
		}
		if strings.Contains(lowerName, "sce_sys/") &&
			!strings.HasSuffix(lowerName, "sce_sys/param.sfo") &&
			!strings.HasSuffix(lowerName, "sce_sys/keystone") {
			continue
		}
		relative := expectedRel[lowerName]
		returnedName, ok := returnedLower[strings.ToLower(root+relative)]
		if !ok {
			return fmt.Errorf("返回结果缺少文件：%s", relative)
		}
		expectedData := expectedFiles[name]
		returnedData := returnedFiles[returnedName]
		if strings.HasSuffix(lowerName, "sce_sys/param.sfo") {
			if err := verifyUploadSFOIdentity(expectedData, returnedData); err != nil {
				return err
			}
		} else if !bytes.Equal(expectedData, returnedData) {
			return fmt.Errorf("返回的文件内容与提交不一致：%s", relative)
		}
	}
	return nil
}

func splitUploadZipPath(name string) (string, string) {
	index := strings.LastIndex(name, "/")
	if index < 0 {
		return "", name
	}
	return name[:index], name[index+1:]
}

func validateSentASAVTemplate(template []byte, leaf string) error {
	if _, err := asavHeader(template); err != nil {
		return fmt.Errorf("%s：原始 chives.dat 不是有效的 ASAV（%v）", leaf, err)
	}
	if problems := asavVerify(template); len(problems) > 0 {
		return fmt.Errorf("%s：原始 chives.dat 的 ASAV 校验失败（%s）", leaf, problems[0])
	}
	if strings.EqualFold(leaf, "memory.dat") {
		if len(template) != 2*1024*1024 {
			return fmt.Errorf("%s：原始 ASAV 自动保存容量不是 2 MiB", leaf)
		}
		return nil
	}
	if !strings.EqualFold(string(asavHeaderSlot(template)), leaf) {
		return fmt.Errorf("%s：原始 ASAV 头中的槽位名不一致", leaf)
	}
	return nil
}

func validateReturnedASAVStory(native []byte, leaf string, template, jsav []byte) error {
	info, err := asavHeader(native)
	if err != nil {
		return fmt.Errorf("%s：返回的 ASAV 无效（%v）", leaf, err)
	}
	if problems := asavVerify(native); len(problems) > 0 {
		return fmt.Errorf("%s：返回的 ASAV 校验失败（%s）", leaf, problems[0])
	}
	if strings.EqualFold(leaf, "memory.dat") {
		if len(native) != 2*1024*1024 {
			return fmt.Errorf("%s：返回的自动保存 ASAV 容量不是 2 MiB", leaf)
		}
	} else {
		if len(native) != info.end {
			if len(native) != len(template) {
				return fmt.Errorf("%s：返回的 ASAV 物理长度与原始模板不一致", leaf)
			}
			for index := info.end; index < len(native); index++ {
				if native[index] != 0 && native[index] != template[index] {
					return fmt.Errorf("%s：返回的 ASAV 声明长度之后存在无法识别的数据", leaf)
				}
			}
		}
		if !strings.EqualFold(string(asavHeaderSlot(native)), leaf) {
			return fmt.Errorf("%s：返回的 ASAV 头中的槽位名不一致", leaf)
		}
	}
	if len(template) < asavHeaderSize || len(native) < asavHeaderSize {
		return fmt.Errorf("%s：返回的 ASAV 模板长度无效", leaf)
	}
	for index := 0; index < asavHeaderSize; index++ {
		if (index >= 0x18 && index < 0x20) ||
			(index >= 0x160 && index < 0x164) ||
			(index >= 0x168 && index < 0x16c) {
			continue
		}
		if template[index] != native[index] {
			return fmt.Errorf("%s：返回的 ASAV 模板身份发生变化", leaf)
		}
	}
	decoded, err := asavDecode(native)
	if err != nil {
		return fmt.Errorf("%s：返回的 ASAV 无法解码（%v）", leaf, err)
	}
	if !bytes.Equal(decoded, jsav) {
		return fmt.Errorf("%s：返回的 ASAV 解码内容与提交的 JSAV 不一致", leaf)
	}
	return nil
}

func verifyUploadSFOIdentity(expected, returned []byte) error {
	before, err := uploadSFOIdentity(expected)
	if err != nil {
		return fmt.Errorf("提交的 param.sfo 身份信息无效：%v", err)
	}
	after, err := uploadSFOIdentity(returned)
	if err != nil {
		return fmt.Errorf("返回的 param.sfo 身份信息无效：%v", err)
	}
	for name, digest := range before {
		if after[name] != digest {
			return fmt.Errorf("param.sfo 的 %s 与提交的不一致", name)
		}
	}
	return nil
}

func uploadSFOIdentity(raw []byte) (map[string][32]byte, error) {
	u32 := func(at int) uint32 { return binary.LittleEndian.Uint32(raw[at : at+4]) }
	if len(raw) < 20 || u32(0) != 0x46535000 {
		return nil, fmt.Errorf("param.sfo 标识无效")
	}
	keys, values, count := int(u32(8)), int(u32(12)), int(u32(16))
	if count > 1024 || 20+count*16 > keys || keys > values || values > len(raw) {
		return nil, fmt.Errorf("param.sfo 表结构无效")
	}
	fields := make(map[string][32]byte)
	for index := 0; index < count; index++ {
		at := 20 + index*16
		if at+16 > len(raw) {
			return nil, fmt.Errorf("param.sfo 字段越界")
		}
		nameStart := keys + int(binary.LittleEndian.Uint16(raw[at:at+2]))
		size := int(u32(at + 4))
		capacity := int(u32(at + 8))
		start := values + int(u32(at+12))
		if nameStart < 0 || nameStart >= values || size > capacity || start+capacity > len(raw) {
			return nil, fmt.Errorf("param.sfo 字段大小无效")
		}
		end := bytes.IndexByte(raw[nameStart:values], 0)
		if end < 0 {
			return nil, fmt.Errorf("param.sfo 字段名无效")
		}
		nameBytes := raw[nameStart : nameStart+end]
		for _, value := range nameBytes {
			if value >= 0x80 {
				return nil, fmt.Errorf("param.sfo 字段名不是 ASCII")
			}
		}
		name := string(nameBytes)
		if name != "ACCOUNT_ID" && name != "TITLE_ID" && name != "SAVEDATA_DIRECTORY" {
			continue
		}
		if _, duplicate := fields[name]; duplicate {
			return nil, fmt.Errorf("param.sfo 身份字段重复：%s", name)
		}
		fields[name] = sha256.Sum256(raw[start : start+size])
		if name == "ACCOUNT_ID" && size != 8 {
			return nil, fmt.Errorf("param.sfo 的 ACCOUNT_ID 长度无效")
		}
	}
	if _, exists := fields["ACCOUNT_ID"]; !exists {
		return nil, fmt.Errorf("param.sfo 缺少 ACCOUNT_ID")
	}
	return fields, nil
}

func readPS5UploadZipFiles(zipPath string) (map[string][]byte, error) {
	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	if len(reader.File) > ps5UploadMaxPackFiles {
		return nil, fmt.Errorf("压缩包文件过多")
	}
	result := make(map[string][]byte)
	seen := make(map[string]struct{})
	var total int64
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		if entry.FileInfo().Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("压缩包包含符号链接")
		}
		if _, err := validatePS5UploadZipName(entry.Name); err != nil {
			return nil, err
		}
		lower := strings.ToLower(entry.Name)
		if _, exists := seen[lower]; exists {
			return nil, fmt.Errorf("压缩包包含重复文件")
		}
		seen[lower] = struct{}{}
		stream, err := entry.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(stream, ps5UploadMaxPackBytes-total+1))
		_ = stream.Close()
		if err != nil {
			return nil, err
		}
		total += int64(len(data))
		if total > ps5UploadMaxPackBytes {
			return nil, fmt.Errorf("压缩包解压后过大")
		}
		if int64(entry.UncompressedSize64) != int64(len(data)) {
			return nil, fmt.Errorf("压缩包成员大小不一致")
		}
		result[entry.Name] = data
	}
	return result, nil
}

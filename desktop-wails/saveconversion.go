package main

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"xcsave/modulehub/saveshare"
	"xcsavebeta/saveformat/gta"
)

// Resolve only the exact target member in the retained original import pack.
// Neither the frontend nor a sharing package chooses a template path.
func originalConversionTemplate(m RawWorkspaceManifest, target string) ([]byte, error) {
	root, err := os.OpenRoot(m.DownloadDir)
	if err != nil {
		return nil, errors.New("无法读取目标备份的原始模板")
	}
	defer root.Close()
	f, err := root.Open(filepath.FromSlash(rawImportPackRel))
	if err != nil {
		return nil, errors.New("目标备份缺少原始导入包，请重新导入备份")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	z, err := zip.NewReader(f, info.Size())
	if err != nil {
		return nil, errors.New("目标备份的原始导入包无效")
	}
	var found *zip.File
	for _, entry := range z.File {
		if strings.EqualFold(entry.Name, target) {
			if found != nil {
				return nil, errors.New("目标模板匹配不唯一")
			}
			found = entry
		}
	}
	if found == nil || found.Name != target || !found.Mode().IsRegular() || found.UncompressedSize64 > uint64(saveshare.Limit) {
		return nil, errors.New("未找到唯一、完整的原始目标模板")
	}
	stream, err := found.Open()
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	data, err := io.ReadAll(io.LimitReader(stream, saveshare.Limit+1))
	if err != nil || len(data) == 0 || len(data) > saveshare.Limit || uint64(len(data)) != found.UncompressedSize64 {
		return nil, errors.New("原始目标模板读取或校验失败")
	}
	return data, nil
}

func targetConversionFormat(m RawWorkspaceManifest, t SaveTarget) string {
	if !gta.Supports(t.TitleID, t.File) {
		return ""
	}
	template, err := originalConversionTemplate(m, t.Path)
	if err != nil {
		return ""
	}
	return replacementEncoding(template)
}

func prepareReplacementData(m RawWorkspaceManifest, t SaveTarget, old, data []byte, sourceName string, convert bool) ([]byte, error) {
	if convert && gta.Supports(t.TitleID, t.File) && gta.Supports(t.TitleID, sourceName) && replacementEncoding(data) != "" {
		template, err := originalConversionTemplate(m, t.Path)
		if err != nil {
			return nil, err
		}
		result, err := gta.Convert(data, template, sourceName, t.File)
		if err != nil {
			return nil, fmt.Errorf("%s 格式转换失败，未写入：%w", t.File, err)
		}
		return result, nil
	}
	required := t.ConversionFormat
	if required == "" {
		required = replacementEncoding(old)
	}
	if err := validateReplacementEncoding(t.File, required, replacementEncoding(data)); err != nil {
		return nil, err
	}
	return data, nil
}

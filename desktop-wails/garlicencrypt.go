package main

import (
	"context"
	"fmt"
	"strings"
)

// encryptUploadImageWithProgress re-encrypts one decrypted save image workspace
// through the personal GarlicSaves service. The result is a ZIP containing one
// encrypted image; staging and round-trip verification happen in the upload
// preparation layer.
func (c *garlicClient) encryptUploadImageWithProgress(ctx context.Context, workspacePath, resultPath, accountID string, progress func(garlicFileJobProgress)) error {
	accountID = strings.ToLower(strings.TrimSpace(accountID))
	if !ps5UploadAccountRE.MatchString(accountID) {
		return fmt.Errorf("存档账号标识无效")
	}
	if strings.TrimSpace(workspacePath) == "" || strings.TrimSpace(resultPath) == "" {
		return fmt.Errorf("加密工作区路径为空")
	}
	if strings.EqualFold(workspacePath, resultPath) {
		return fmt.Errorf("加密结果不能覆盖工作区")
	}
	fields := map[string]string{
		"operation":  "encrypt",
		"account_id": accountID,
		"platform":   "ps5",
	}
	files := []garlicJobFile{{Name: "workspace.zip", Path: workspacePath}}
	return c.runGarlicFileJobLabeled(ctx, "加密", fields, files, resultPath, progress)
}

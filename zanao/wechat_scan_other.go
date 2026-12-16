//go:build !windows || (!amd64 && !arm64)

package zanao

// scanWeChatTokens 仅在 Windows 上读取本地微信小程序运行时内存，其他平台直接返回空。
func scanWeChatTokens() []weChatMemoryToken {
	return nil
}

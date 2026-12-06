//go:build linux || darwin

package main

import "fmt"

// wechatExtractKey is a stub: WeChat 3.9's SQLCipher key exists only in the
// Windows client's memory, and there is no equivalent local client on Linux or
// macOS to read it from. Returning an explicit reason keeps the report honest
// ("decryption unavailable") instead of pretending the databases are empty.
func wechatExtractKey() ([]byte, string, error) {
	return nil, "", fmt.Errorf("WeChat database decryption needs a running Windows client")
}

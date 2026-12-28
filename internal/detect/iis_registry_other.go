//go:build !windows

package detect

// IIS only runs on Windows, this keeps the package building everywhere
func readIisInfo() iisInfo { return iisInfo{} }

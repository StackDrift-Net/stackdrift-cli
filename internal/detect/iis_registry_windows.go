//go:build windows

package detect

import "golang.org/x/sys/windows/registry"

const (
	inetStpKey = `SOFTWARE\Microsoft\InetStp`
	w3svcKey   = `SYSTEM\CurrentControlSet\Services\W3SVC`
)

// A missing key means IIS is not installed, which is the normal case
func readIisInfo() iisInfo {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, inetStpKey, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return iisInfo{}
	}
	defer key.Close()

	return iisInfo{
		Major:     dwordValue(key, "MajorVersion"),
		Minor:     dwordValue(key, "MinorVersion"),
		WebServer: keyExists(w3svcKey),
	}
}

// Unreadable reads as -1 so a missing minor is not mistaken for zero
func dwordValue(key registry.Key, name string) int {
	value, _, err := key.GetIntegerValue(name)
	if err != nil || value > 1<<16 {
		return -1
	}
	return int(value)
}

func keyExists(path string) bool {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return false
	}
	key.Close()
	return true
}

package detect

import "strconv"

// What the InetStp registry key and the W3SVC service answer with. Kept apart
// from the read itself so the mapping is testable off Windows
type iisInfo struct {
	Major     int
	Minor     int
	WebServer bool
}

// iisTechnology reports IIS by its major and minor version, the same shape the
// catalog lines use. InetStp survives with only the management console
// installed, so the W3SVC service decides whether a web server is there
func iisTechnology(info iisInfo) (Technology, bool) {
	if !info.WebServer || info.Major <= 0 || info.Minor < 0 {
		return Technology{}, false
	}
	return Technology{
		Name:     "IIS",
		Version:  strconv.Itoa(info.Major) + "." + strconv.Itoa(info.Minor),
		Category: "Framework",
		Source:   SourceHost,
	}, true
}

func scanIisHost(result *Result) {
	if tech, found := iisTechnology(readIisInfo()); found {
		result.Technologies = append(result.Technologies, tech)
	}
}

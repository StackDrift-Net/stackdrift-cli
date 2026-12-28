package detect

import "testing"

func TestIisTechnology_Iis10_ReportsTheCatalogLine(t *testing.T) {
	tech, found := iisTechnology(iisInfo{Major: 10, Minor: 0, WebServer: true})

	if !found || tech.Name != "IIS" || tech.Version != "10.0" {
		t.Fatalf("got %+v %v", tech, found)
	}
}

func TestIisTechnology_Iis85_KeepsTheMinor(t *testing.T) {
	tech, _ := iisTechnology(iisInfo{Major: 8, Minor: 5, WebServer: true})

	if tech.Version != "8.5" {
		t.Fatalf("got %q", tech.Version)
	}
}

func TestIisTechnology_Found_IsAHostFramework(t *testing.T) {
	tech, _ := iisTechnology(iisInfo{Major: 10, WebServer: true})

	if tech.Category != "Framework" || tech.Source != SourceHost {
		t.Fatalf("got %q %q", tech.Category, tech.Source)
	}
}

// The management console alone writes InetStp, so a version with no web
// server service is not an IIS that serves anything
func TestIisTechnology_NoWebServer_IsNotReported(t *testing.T) {
	if _, found := iisTechnology(iisInfo{Major: 10, WebServer: false}); found {
		t.Fatal("reported IIS with no web server service")
	}
}

func TestIisTechnology_NoVersion_IsNotReported(t *testing.T) {
	if _, found := iisTechnology(iisInfo{WebServer: true}); found {
		t.Fatal("reported IIS with no major version")
	}
}

func TestIisTechnology_NegativeMinor_IsNotReported(t *testing.T) {
	if _, found := iisTechnology(iisInfo{Major: 10, Minor: -1, WebServer: true}); found {
		t.Fatal("reported a negative minor version")
	}
}

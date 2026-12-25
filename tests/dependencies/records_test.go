// SPDX-License-Identifier: MPL-2.0

// Package dependencies checks the records that Dependabot cannot update.
package dependencies

import (
	"encoding/json"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile("../../" + path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func checkRecord(t *testing.T, path string, entries ...string) {
	t.Helper()
	text := read(t, path)
	for _, entry := range entries {
		if !strings.Contains(text, entry) {
			t.Errorf("update %s to include %q", path, entry)
		}
	}
}

func TestGoDependencyRecords(t *testing.T) {
	// Let Go parse both direct and indirect requirements without downloading modules.
	out, err := exec.Command("go", "mod", "edit", "-json", "../../go.mod").Output()
	if err != nil {
		t.Fatal(err)
	}
	var mod struct {
		Require []struct{ Path, Version string }
	}
	if err := json.Unmarshal(out, &mod); err != nil {
		t.Fatal(err)
	}
	versions := make(map[string]string)
	for _, dep := range mod.Require {
		versions[dep.Path] = dep.Version
	}
	version := func(module string) string {
		t.Helper()
		if versions[module] == "" {
			t.Fatalf("%s missing from go.mod, review its dependency records", module)
		}
		return versions[module]
	}

	checkRecord(t, "third_party/RENDEZVOUS.md", "**"+version("github.com/coder/websocket")+"**")
	checkRecord(t, "third_party/QR.md", "`"+version("github.com/skip2/go-qrcode")+"`")
	for _, dep := range []struct {
		module, source string
		patents        bool
	}{
		{"github.com/libp2p/zeroconf/v2", "https://github.com/libp2p/zeroconf/tree/", false},
		{"github.com/miekg/dns", "https://github.com/miekg/dns/tree/", false},
		{"golang.org/x/net", "https://pkg.go.dev/golang.org/x/net@", true},
		{"golang.org/x/sys", "https://pkg.go.dev/golang.org/x/sys@", true},
	} {
		v := version(dep.module)
		checkRecord(t, "third_party/DISCOVERY.md", "("+dep.source+v+") | "+v+" |")
		prefix := dep.module + " " + v + " — "
		checkRecord(t, "third_party/DISCOVERY-NOTICES.txt", prefix+"LICENSE")
		if dep.patents {
			checkRecord(t, "third_party/DISCOVERY-NOTICES.txt", prefix+"PATENTS")
		}
	}
}

func TestGradleDistributionRecord(t *testing.T) {
	const wrapper = "apps/android/gradle/wrapper/gradle-wrapper.properties"
	properties := read(t, wrapper)
	property := func(pattern string) string {
		t.Helper()
		match := regexp.MustCompile("(?m)^" + pattern + "\\r?$").FindStringSubmatch(properties)
		if match == nil {
			t.Fatalf("expected %q in %s", pattern, wrapper)
		}
		return match[1]
	}
	version := property(`distributionUrl=.*/gradle-([^/]+)-bin\.zip`)
	checksum := property(`distributionSha256Sum=([0-9a-f]{64})`)
	checkRecord(t, "docs/DEVELOPMENT.md",
		"| Gradle | "+version+",",
		"`"+checksum+"`",
		"https://docs.gradle.org/"+version+"/release-notes.html",
		"https://docs.gradle.org/"+version+"/userguide/gradle_wrapper.html",
		"https://github.com/gradle/gradle/blob/v"+version+"/LICENSE")
}

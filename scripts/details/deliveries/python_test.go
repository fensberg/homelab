package deliveries

import (
	"strings"
	"testing"
	"time"
)

const uvLock = `version = 1

[options]
exclude-newer-span = "P7D"

[[package]]
name = "a"
version = "1.0"
source = { registry = "https://pypi.org/simple" }
dependencies = [
    { name = "b" },
]
sdist = { url = "https://x/a.tar.gz", hash = "sha256:` + aHash + `", size = 1, upload-time = "2026-12-01T10:00:00.5Z" }
wheels = [
    { url = "https://x/a.whl", hash = "sha256:` + bHash + `", size = 1, upload-time = "2026-12-02T10:00:00Z" },
]

[[package]]
name = "tools"
version = "0"
source = { virtual = "." }

[package.dev-dependencies]
a = [
    { name = "a" },
]
`

const (
	aHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	bHash = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// A package is read with every file of its and the day the last of them came
// out, and the project that asks for it is none.
func TestUVsLockIsReadByPackage(t *testing.T) {
	got, err := PythonPackages(uvLock)
	a := got["a"]
	if err != nil || len(got) != 1 || a.Version != "1.0" || strings.Join(a.Hashes, " ") != aHash+" "+bHash || !a.Since.Equal(time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("read %+v (%v)", got, err)
	}
	if got := PythonTool("a", "1.0"); got != `a = ["a==1.0"]` {
		t.Errorf("a tool is written %s", got)
	}
}

func TestALockOfUVsThatSaysTooLittleIsRefused(t *testing.T) {
	second := strings.Replace(uvLock[strings.Index(uvLock, "\n[[package]]"):strings.Index(uvLock, "\n[[package]]\nname = \"tools\"")], `"1.0"`, `"2.0"`, 1)
	for name, c := range map[string]struct{ lock, want string }{
		"nothing in it":       {"version = 1\n", "holds no package"},
		"one with no hash":    {strings.ReplaceAll(uvLock, "sha256:", "md5:"), "no name, version, hash or date"},
		"one with no date":    {strings.ReplaceAll(uvLock, "upload-time", "size"), "no name, version, hash or date"},
		"a date that is none": {strings.ReplaceAll(uvLock, "2026-12-02T10:00:00Z", "yesterday"), "a: parsing time"},
		"a package twice":     {uvLock + second, "a is held at 1.0 and at 2.0"},
	} {
		if _, err := PythonPackages(c.lock); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

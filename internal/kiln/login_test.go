package kiln

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// TestReadLogin holds what kiln reads of the login shell's environment, from a real /bin/zsh. Each row's HOME holds a
// .zprofile that exports a PATH of claude and git, then the row's own lines.
func TestReadLogin(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	shell(t, bin, `printf '#!/bin/sh\nexec %s "$@"\n' "$(command -v git)" >git && printf '#!/bin/sh\n' >claude && `+
		"chmod +x git claude")
	for _, tt := range []struct {
		name, profile, shell string
		// want holds a value the read holds for each name, or "" for a name it lacks. failed is a read's error.
		want   map[string]string
		failed string
	}{
		{name: "an export replaces the daemon's value, and a startup file's output is no variable",
			profile: "echo PRINTED=1; export GOPATH=/exported", want: map[string]string{"GOPATH": "/exported",
				"KILN_NOW": "2026-12-08T10:00:00Z", "PRINTED": "", DaemonVar: ""}},
		{name: "a shell that ends with an error", profile: "echo 'no such volume' >&2; exit 3",
			failed: "the login shell /bin/zsh ended with exit status 3: no such volume"},
		{name: "a shell that cannot start", shell: "/no/such/zsh",
			failed: "the login shell /no/such/zsh could not start: fork/exec /no/such/zsh: no such file or directory"},
		{name: "a PATH with no claude", profile: "export PATH=/usr/bin:/bin",
			failed: "the login shell /bin/zsh printed a PATH that holds no claude: /usr/bin:/bin"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			profile := "export PATH=" + bin + "\n" + tt.profile + "\n"
			if err := os.WriteFile(filepath.Join(home, ".zprofile"), []byte(profile), 0o644); err != nil {
				t.Fatal(err)
			}

			env := []string{"HOME=" + home, "SHELL=" + cmpOr(tt.shell, "/bin/zsh"), "PATH=/usr/bin:/bin", "GOPATH=/daemon",
				"KILN_NOW=2026-12-08T10:00:00Z", DaemonVar + "=1"}
			read, err := readLogin(t.Context(), home, env)
			if failed, _ := errors.AsType[*loginFailed](err); fmt.Sprint(failed) != cmpOr(tt.failed, "<nil>") {
				t.Fatalf("the read answered %v, want %q", err, tt.failed)
			}

			for name, want := range tt.want {
				if got := envValue(read.env, name); got != want {
					t.Errorf("the read holds %s=%q, want %q", name, got, want)
				}
			}
		})
	}
}

// TestProxyOf holds which proxy a request of the look takes, from the environment the login shell exported.
func TestProxyOf(t *testing.T) {
	t.Parallel()
	env := []string{"https_proxy=proxy.corp:3128", "HTTP_PROXY=http://plain.corp:80",
		"NO_PROXY=.internal, *.lan, .corp.example, API.ANTHROPIC.COM"}
	for target, want := range map[string]string{
		"https://api.anthropic.com":   "",
		"https://api.example.com":     "http://proxy.corp:3128",
		"https://corp.example":        "http://proxy.corp:3128",
		"http://api.example.com":      "http://plain.corp:80",
		"https://models.internal":     "",
		"https://api.models.internal": "",
		"https://box.lan":             "",
		"http://127.0.0.1:8080/x":     "",
		"https://localhost":           "",
	} {
		req, err := http.NewRequest(http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}

		got, err := proxyOf(env)(req)
		shown := ""
		if got != nil {
			shown = got.String()
		}

		if err != nil || shown != want {
			t.Errorf("a request of %s takes the proxy %q, %v; want %q", target, shown, err, want)
		}
	}
}

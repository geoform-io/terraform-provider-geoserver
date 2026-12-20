package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodSLD = `<StyledLayerDescriptor version="1.0.0" xmlns="http://www.opengis.net/sld"><NamedLayer><Name>n</Name><UserStyle><FeatureTypeStyle><Rule>
<PolygonSymbolizer><Fill><CssParameter name="fill">#ff0000</CssParameter></Fill></PolygonSymbolizer></Rule></FeatureTypeStyle></UserStyle></NamedLayer></StyledLayerDescriptor>`

func lint(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := Run(Env{Args: append([]string{"lint-sld"}, args...), Stdout: &out, Stderr: &errb, Getenv: func(string) string { return "" }})
	return code, out.String(), errb.String()
}

func TestLintSLD(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.sld")
	bad := filepath.Join(dir, "sub", "bad.sld")
	warn := filepath.Join(dir, "warn.sld")
	if err := os.MkdirAll(filepath.Dir(bad), 0o750); err != nil {
		t.Fatal(err)
	}
	for f, c := range map[string]string{
		good: goodSLD,
		bad:  strings.Replace(goodSLD, "#ff0000", "rojo", 1),
		warn: strings.Replace(goodSLD, "<Rule>", "<Rule><Name>a</Name></Rule><Rule>", 1),
	} {
		if err := os.WriteFile(f, []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if code, out, _ := lint(t, good); code != ExitOK || !strings.Contains(out, "0 error(es), 0 aviso(s)") {
		t.Errorf("good: code=%d out=%q", code, out)
	}
	code, out, _ := lint(t, bad)
	if code != ExitInvalidArg || !strings.Contains(out, "bad.sld:2: error: color") {
		t.Errorf("bad: code=%d out=%q", code, out)
	}
	if code, _, _ := lint(t, warn); code != ExitOK {
		t.Errorf("warn sin --strict debe pasar, code=%d", code)
	}
	if code, _, _ := lint(t, "--strict", warn); code != ExitInvalidArg {
		t.Errorf("warn con --strict debe fallar, code=%d", code)
	}
	// Un directorio se expande recursivamente.
	if code, out, _ := lint(t, dir); code != ExitInvalidArg || !strings.Contains(out, "3 fichero(s)") {
		t.Errorf("dir: code=%d out=%q", code, out)
	}

	code, out, _ = lint(t, "--format", "json", bad)
	var is []struct {
		File, Severity, Message string
		Line                    int
	}
	if err := json.Unmarshal([]byte(out), &is); err != nil || code != ExitInvalidArg || len(is) != 1 || is[0].Severity != "error" || is[0].Line != 2 {
		t.Errorf("json: code=%d err=%v out=%q", code, err, out)
	}
	if _, out, _ := lint(t, "--format", "github", bad); !strings.HasPrefix(out, "::error file="+bad+",line=2::") {
		t.Errorf("github: %q", out)
	}
}

func TestLintSLD_Usage(t *testing.T) {
	if code, _, _ := lint(t); code != ExitInvalidArg {
		t.Errorf("sin argumentos: %d", code)
	}
	if code, _, _ := lint(t, "/no/existe.sld"); code != ExitInvalidArg {
		t.Errorf("fichero inexistente: %d", code)
	}
	if code, _, _ := lint(t, "--format", "xml", t.TempDir()); code != ExitInvalidArg {
		t.Errorf("formato inválido: %d", code)
	}
	if code, _, e := lint(t, t.TempDir()); code != ExitInvalidArg || !strings.Contains(e, "ningún fichero .sld") {
		t.Errorf("directorio vacío: %d %q", code, e)
	}
}

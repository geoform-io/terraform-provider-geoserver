package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/geoform-io/terraform-provider-geoserver/internal/sld"
)

// runLintSLD valida ficheros SLD (o directorios con *.sld) sin contactar con
// GeoServer. Sale con ExitInvalidArg si hay errores (o avisos con --strict).
func runLintSLD(e Env, args []string) int {
	fset := flag.NewFlagSet("geoform lint-sld", flag.ContinueOnError)
	fset.SetOutput(e.Stderr)
	strict := fset.Bool("strict", false, "los avisos también hacen fallar")
	format := fset.String("format", "text", "formato de salida: text, json o github (anotaciones de GitHub Actions)")
	if err := fset.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return ExitOK
		}
		return ExitInvalidArg
	}
	if fset.NArg() == 0 {
		fmt.Fprintln(e.Stderr, "uso: geoform lint-sld [--strict] [--format text|json|github] <fichero.sld|directorio>...")
		return ExitInvalidArg
	}
	if *format != "text" && *format != "json" && *format != "github" {
		fmt.Fprintf(e.Stderr, "formato %q no válido (text, json o github)\n", *format)
		return ExitInvalidArg
	}
	files, err := collectSLD(fset.Args())
	if err != nil {
		fmt.Fprintln(e.Stderr, err)
		return ExitInvalidArg
	}

	type jsonIssue struct {
		File     string `json:"file"`
		Severity string `json:"severity"`
		Line     int    `json:"line,omitempty"`
		Path     string `json:"path,omitempty"`
		Message  string `json:"message"`
	}
	var all []jsonIssue
	nErr, nWarn := 0, 0
	for _, f := range files {
		b, err := os.ReadFile(f) // #nosec G304 -- la ruta la elige quien ejecuta la herramienta
		if err != nil {
			fmt.Fprintf(e.Stderr, "no se puede leer %s: %v\n", f, err)
			return ExitInvalidArg
		}
		for _, is := range sld.Lint(b) {
			if is.Severity == sld.Error {
				nErr++
			} else {
				nWarn++
			}
			ji := jsonIssue{File: f, Severity: is.Severity.String(), Line: is.Line, Path: is.Path, Message: is.Message}
			all = append(all, ji)
			switch *format {
			case "text":
				loc := f
				if is.Line > 0 {
					loc = fmt.Sprintf("%s:%d", f, is.Line)
				}
				fmt.Fprintf(e.Stdout, "%s: %s: %s\n", loc, is.Severity, is.Message)
				if is.Path != "" {
					fmt.Fprintf(e.Stdout, "    en %s\n", is.Path)
				}
			case "github":
				fmt.Fprintf(e.Stdout, "::%s file=%s,line=%d::%s\n", is.Severity, ghEscape(f), max(is.Line, 1), ghEscape(is.Message))
			}
		}
	}
	if *format == "json" {
		if all == nil {
			all = []jsonIssue{}
		}
		enc := json.NewEncoder(e.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(all)
	} else if *format == "text" {
		fmt.Fprintf(e.Stdout, "%d fichero(s), %d error(es), %d aviso(s)\n", len(files), nErr, nWarn)
	}
	if nErr > 0 || *strict && nWarn > 0 {
		return ExitInvalidArg
	}
	return ExitOK
}

func ghEscape(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ",", "%2C", ":", "%3A").Replace(s)
}

// collectSLD expande directorios a sus ficheros .sld (recursivo, ordenados).
func collectSLD(paths []string) ([]string, error) {
	var out []string
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			out = append(out, p)
			continue
		}
		err = filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() && strings.EqualFold(filepath.Ext(path), ".sld") {
				out = append(out, path)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(out)
	if len(out) == 0 {
		return nil, fmt.Errorf("no se ha encontrado ningún fichero .sld en %s", strings.Join(paths, ", "))
	}
	return out, nil
}

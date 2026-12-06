// Command apidoc writes a Markdown API reference for this module's packages,
// from their doc comments, using only the standard library.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/ast"
	"go/doc"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const module = "github.com/muratcanozdemir/nf-doctor"

func main() {
	root := flag.String("root", ".", "module root")
	out := flag.String("out", "docs/api.md", "output file")
	flag.Parse()
	page, err := render(*root)
	if err == nil {
		err = os.WriteFile(*out, page, 0o644)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "apidoc:", err)
		os.Exit(1)
	}
}

// render documents every package under cmd and internal.
func render(root string) ([]byte, error) {
	var page bytes.Buffer
	page.WriteString("---\ntitle: Go API\n---\n\n# Go API\n\n" +
		"Generated from the doc comments. All packages except the command are internal: " +
		"they are documented for contributors and are not an importable API.\n\n{% raw %}\n")
	for _, top := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			switch {
			case err != nil:
				return err
			case !d.IsDir():
				return nil
			case d.Name() == "testdata":
				return filepath.SkipDir
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			return renderPackage(&page, path, module+"/"+filepath.ToSlash(rel))
		})
		if err != nil {
			return nil, err
		}
	}
	page.WriteString("{% endraw %}\n")
	return page.Bytes(), nil
}

func renderPackage(page *bytes.Buffer, dir, importPath string) error {
	names, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return err
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		files = append(files, file)
	}
	if len(files) == 0 {
		return nil
	}
	pkg, err := doc.NewFromFiles(fset, files, importPath)
	if err != nil {
		return err
	}
	comment := func(text string) {
		p := pkg.Printer()
		p.HeadingLevel = 4
		page.Write(p.Markdown(pkg.Parser().Parse(text)))
		page.WriteString("\n")
	}
	code := func(node any) error {
		page.WriteString("```go\n")
		if err := printer.Fprint(page, fset, node); err != nil {
			return err
		}
		page.WriteString("\n```\n\n")
		return nil
	}
	fmt.Fprintf(page, "## %s\n\n`%s`\n\n", strings.TrimPrefix(importPath, module+"/"), importPath)
	comment(pkg.Doc)
	funcs := pkg.Funcs
	for _, v := range append(pkg.Consts, pkg.Vars...) {
		if err := code(v.Decl); err != nil {
			return err
		}
		comment(v.Doc)
	}
	for _, t := range pkg.Types {
		fmt.Fprintf(page, "### type %s\n\n", t.Name)
		if err := code(t.Decl); err != nil {
			return err
		}
		comment(t.Doc)
		funcs = append(funcs, t.Funcs...)
		funcs = append(funcs, t.Methods...)
	}
	for _, f := range funcs {
		fmt.Fprintf(page, "### func %s\n\n", f.Name)
		f.Decl.Body = nil
		if err := code(f.Decl); err != nil {
			return err
		}
		comment(f.Doc)
	}
	return nil
}

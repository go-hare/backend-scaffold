package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func check(root string) ([]string, error) {
	var violations []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "bin", "kitex_gen":
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.HasPrefix(rel, "pkg/boot/") || strings.HasPrefix(rel, "scripts/") {
			return nil
		}
		positions := token.NewFileSet()
		file, err := parser.ParseFile(positions, path, nil, 0)
		if err != nil {
			return err
		}
		imports := map[string]string{}
		for _, spec := range file.Imports {
			p, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			alias := filepath.Base(p)
			if spec.Name != nil {
				alias = spec.Name.Name
			}
			imports[alias] = p
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			banned := false
			if id, ok := sel.X.(*ast.Ident); ok {
				p := imports[id.Name]
				name := sel.Sel.Name
				switch p {
				case "github.com/cloudwego/hertz/pkg/app/server", "github.com/cloudwego/kitex/server", "github.com/cloudwego/kitex/client":
					banned = name == "New" || name == "Default" || strings.HasPrefix(name, "With")
				case "github.com/kitex-contrib/registry-consul", "github.com/hashicorp/consul/api":
					banned = strings.HasPrefix(name, "New")
				case "gorm.io/gorm", "gorm.io/driver/postgres":
					banned = name == "Open"
				}
			}
			switch sel.Sel.Name {
			case "SetMaxOpenConns", "SetMaxIdleConns", "SetConnMaxLifetime", "SetConnMaxIdleTime":
				banned = true
			}
			if banned {
				violations = append(violations, fmt.Sprintf("%s:%d 公共初始化必须放在 pkg/boot", rel, positions.Position(call.Pos()).Line))
			}
			return true
		})
		return nil
	})
	return violations, err
}
func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	violations, err := check(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if len(violations) > 0 {
		for _, v := range violations {
			fmt.Fprintln(os.Stderr, v)
		}
		os.Exit(1)
	}
	fmt.Println("PASS 公共初始化边界检查")
}

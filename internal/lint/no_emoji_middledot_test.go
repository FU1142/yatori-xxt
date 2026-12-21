package lint

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func isDisallowedTextRune(r rune) bool {
	switch r {
	case 0x2713:
		return false
	case 0x00B7, 0x30FB, 0x2027, 0xFE0F, 0x200D:
		return true
	}
	if r >= 0x1F000 && r <= 0x1FAFF {
		return true
	}
	if r >= 0x2600 && r <= 0x27BF {
		return true
	}
	if r >= 0x2300 && r <= 0x23FF {
		return true
	}
	return false
}

func TestNoEmojiOrMiddleDot(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		relSlash := filepath.ToSlash(rel)
		if relSlash == "internal/xxtcore/ocr/char_code.go" {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Errorf("parse %s: %v", relSlash, err)
			return nil
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || (lit.Kind != token.STRING && lit.Kind != token.CHAR) {
				return true
			}
			val, unquoteErr := strconv.Unquote(lit.Value)
			if unquoteErr != nil {
				return true
			}
			for _, r := range val {
				if isDisallowedTextRune(r) {
					pos := fset.Position(lit.Pos())
					t.Errorf("%s:%d: disallowed emoji or middle dot U+%04X in %s", relSlash, pos.Line, r, lit.Value)
					break
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCheckMarkAllowed(t *testing.T) {
	if isDisallowedTextRune(0x2713) {
		t.Fatal("check mark must be allowed")
	}
	for _, r := range []rune{0x00B7, 0xFE0F, 0x1F600, 0x2705} {
		if !isDisallowedTextRune(r) {
			t.Fatalf("unexpected allowed rune %U", r)
		}
	}
}

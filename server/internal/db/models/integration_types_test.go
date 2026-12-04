package models_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestAllConnectionTypesComplete fails when a ConnectionType constant is
// missing from AllConnectionTypes (the usage ping only names listed types).
func TestAllConnectionTypesComplete(t *testing.T) {
	t.Parallel()

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "integration.go", nil, 0)
	require.NoError(t, err)

	listed := map[string]bool{}
	for _, c := range models.AllConnectionTypes() {
		listed[string(c)] = true
	}

	found := 0

	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}

		for _, spec := range gen.Specs {
			vs, _ := spec.(*ast.ValueSpec)

			ident, ok := vs.Type.(*ast.Ident)
			if !ok || ident.Name != "ConnectionType" || len(vs.Values) != 1 {
				continue
			}

			lit, ok := vs.Values[0].(*ast.BasicLit)
			require.True(t, ok)

			found++

			require.Truef(t, listed[lit.Value[1:len(lit.Value)-1]],
				"%s is missing from AllConnectionTypes", vs.Names[0].Name)
		}
	}

	require.Len(t, listed, found)
	require.Positive(t, found)
}

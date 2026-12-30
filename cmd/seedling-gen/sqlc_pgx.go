package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"strings"
)

const (
	pgxImportPath         = "github.com/jackc/pgx/v5"
	seedlingpgxImportPath = "github.com/mhiro2/seedling/seedlingpgx"
)

// sqlcStatement is the SQL a sqlc query method runs, read from its body. sqlc
// keeps the query text in an unexported constant, so a batch callback outside
// the sqlc package has to carry its own copy.
type sqlcStatement struct {
	SQL string
	// Args names the params-struct field passed for each placeholder, or is
	// empty for the method's scalar argument.
	Args []string
	// Scan names the model field each returned column is scanned into.
	Scan []string
}

// normalizedBatchHook is a generated seedlingpgx.InsertBatch or DeleteBatch
// callback.
type normalizedBatchHook struct {
	SQL  string
	Args []string // model field passed for each placeholder
	Scan []string // model field each returned column is scanned into
}

// usesPgx reports whether files declare sqlc's DBTX against pgx v5, as sqlc
// does with sql_package: pgx/v5.
func usesPgx(files []*ast.File) bool {
	return slices.ContainsFunc(files, func(file *ast.File) bool {
		if !slices.ContainsFunc(file.Imports, func(imp *ast.ImportSpec) bool {
			return imp.Path.Value == strconv.Quote(pgxImportPath)
		}) {
			return false
		}
		return file.Scope != nil && file.Scope.Lookup("DBTX") != nil
	})
}

// stringConstants collects the package-level string constants of files, which
// is where sqlc keeps its query texts.
func stringConstants(files []*ast.File) map[string]string {
	constants := make(map[string]string)
	for _, file := range files {
		for _, decl := range file.Decls {
			genDecl, ok := decl.(*ast.GenDecl)
			if !ok || genDecl.Tok != token.CONST {
				continue
			}
			for _, spec := range genDecl.Specs {
				valueSpec := spec.(*ast.ValueSpec)
				if len(valueSpec.Names) != 1 || len(valueSpec.Values) != 1 {
					continue
				}
				if value, ok := constantString(valueSpec.Values[0]); ok {
					constants[valueSpec.Names[0].Name] = value
				}
			}
		}
	}
	return constants
}

// constantString evaluates a string literal, or the concatenation of literals
// sqlc writes for a query that contains backquotes.
func constantString(expr ast.Expr) (string, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		value, err := strconv.Unquote(e.Value)
		return value, err == nil
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		left, leftOK := constantString(e.X)
		right, rightOK := constantString(e.Y)
		return left + right, leftOK && rightOK
	default:
		return "", false
	}
}

// parseSqlcStatement reads the statement a sqlc method for pgx runs through
// call, "QueryRow" or "Exec". It returns nil when the body does not have the
// shape sqlc generates.
func parseSqlcStatement(funcDecl *ast.FuncDecl, call string, constants map[string]string) *sqlcStatement {
	if funcDecl.Body == nil {
		return nil
	}
	param, _ := sqlcMethodParam(funcDecl.Type.Params)
	paramName := ""
	if param != nil && len(param.Names) == 1 {
		paramName = param.Names[0].Name
	}

	var runs, scans []*ast.CallExpr
	ast.Inspect(funcDecl.Body, func(node ast.Node) bool {
		if expr, ok := node.(*ast.CallExpr); ok {
			if selector, ok := expr.Fun.(*ast.SelectorExpr); ok {
				switch selector.Sel.Name {
				case call:
					runs = append(runs, expr)
				case "Scan":
					scans = append(scans, expr)
				}
			}
		}
		return true
	})
	if len(runs) != 1 || len(runs[0].Args) < 2 || runs[0].Ellipsis.IsValid() {
		return nil
	}
	query, ok := runs[0].Args[1].(*ast.Ident)
	if !ok {
		return nil
	}
	sql, ok := constants[query.Name]
	if !ok {
		return nil
	}

	statement := &sqlcStatement{SQL: sql}
	for _, arg := range runs[0].Args[2:] {
		if ident, ok := arg.(*ast.Ident); ok && ident.Name == paramName {
			statement.Args = append(statement.Args, "")
			continue
		}
		field, ok := selectedField(arg)
		if !ok || field.owner != paramName {
			return nil
		}
		statement.Args = append(statement.Args, field.name)
	}
	if call != "QueryRow" {
		return statement
	}

	if len(scans) != 1 || len(scans[0].Args) == 0 {
		return nil
	}
	for _, target := range scans[0].Args {
		address, ok := target.(*ast.UnaryExpr)
		if !ok || address.Op != token.AND {
			return nil
		}
		field, ok := selectedField(address.X)
		if !ok {
			return nil
		}
		statement.Scan = append(statement.Scan, field.name)
	}
	return statement
}

type fieldSelection struct {
	owner string
	name  string
}

// selectedField matches an owner.Field expression on a plain variable.
func selectedField(expr ast.Expr) (fieldSelection, bool) {
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return fieldSelection{}, false
	}
	owner, ok := selector.X.(*ast.Ident)
	if !ok {
		return fieldSelection{}, false
	}
	return fieldSelection{owner: owner.Name, name: selector.Sel.Name}, true
}

// buildSqlcBatchHook binds the statement's arguments to the model fields the
// single-row callback passes for them.
func buildSqlcBatchHook(statement *sqlcStatement, paramFields []sqlcParamField, scalarField string) *normalizedBatchHook {
	if statement == nil {
		return nil
	}
	hook := &normalizedBatchHook{SQL: statement.SQL, Scan: statement.Scan}
	for _, arg := range statement.Args {
		if arg == "" {
			hook.Args = append(hook.Args, scalarField)
			continue
		}
		i := slices.IndexFunc(paramFields, func(field sqlcParamField) bool { return field.paramName == arg })
		if i < 0 {
			return nil
		}
		hook.Args = append(hook.Args, paramFields[i].modelField)
	}
	return hook
}

// requireBatchHooks reports a callback whose statement could not be read, so
// asking for batch callbacks never quietly leaves one record per round trip.
func requireBatchHooks(models []normalizedModel, info *SqlcInfo) error {
	if !info.Pgx {
		return errors.New("--pgx-batch needs sqlc code generated with sql_package: pgx/v5")
	}
	for _, model := range models {
		if model.InsertHook != nil && model.InsertBatch == nil {
			return fmt.Errorf("--pgx-batch: cannot read the statement of the insert query for table %q", model.TableName)
		}
		if model.DeleteHook != nil && model.DeleteBatch == nil {
			return fmt.Errorf("--pgx-batch: cannot read the statement of the delete query for table %q", model.TableName)
		}
	}
	return nil
}

// batchImports returns the imports the batch callbacks of models need.
func batchImports(models []normalizedModel) []string {
	var imports []string
	for _, model := range models {
		if model.InsertBatch != nil {
			imports = append(imports, strconv.Quote(pgxImportPath), strconv.Quote(seedlingpgxImportPath))
		}
		if model.DeleteBatch != nil {
			imports = append(imports, strconv.Quote(seedlingpgxImportPath))
		}
	}
	return imports
}

// sqlLiteral renders a query as a raw string literal where Go allows it, so
// the generated file shows the SQL as it was written.
func sqlLiteral(sql string) string {
	if strconv.CanBackquote(strings.ReplaceAll(sql, "\n", "")) {
		return "`" + sql + "`"
	}
	return strconv.Quote(sql)
}

package translator

import (
	"fmt"

	"github.com/antlr4-go/antlr/v4"
	"github.com/cloudspannerecosystem/dynamodb-adapter/pkg/errors"
	"github.com/cloudspannerecosystem/dynamodb-adapter/third_party/amazon_apache/translator/PartiQLParser/parser"
)

// Methods for DELETE Listener
func (l *DeleteQueryListener) EnterDeleteCommand(ctx *parser.DeleteCommandContext) {
	if ctx == nil {
		return
	}
	if fromCtx, ok := ctx.FromClauseSimple().(*parser.FromClauseSimpleExplicitContext); ok && fromCtx != nil && fromCtx.PathSimple() != nil {
		l.Table = fromCtx.PathSimple().GetText()
	}
}

// Extracts WHERE conditions for DELETE
func (l *DeleteQueryListener) EnterPredicateComparison(ctx *parser.PredicateComparisonContext) {
	if ctx == nil || ctx.GetLhs() == nil || ctx.GetOp() == nil || ctx.GetRhs() == nil {
		return
	}
	column := ctx.GetLhs().GetText()
	operator := ctx.GetOp().GetText()
	value := ctx.GetRhs().GetText()

	l.Where = append(l.Where, Condition{
		Column:   column,
		Operator: operator,
		Value:    value,
	})
}

func (l *DeleteQueryListener) EnterPredicateIn(ctx *parser.PredicateInContext) {
	l.hasIn = true
}

func (t *Translator) ToSpannerDelete(query string) (*DeleteUpdateQueryMap, error) {
	tree, err := parsePartiQL(query)
	if err != nil {
		return nil, err
	}

	deleteListener := &DeleteQueryListener{}
	antlr.ParseTreeWalkerDefault.Walk(deleteListener, tree)
	if deleteListener.hasIn {
		return nil, errors.New("ValidationException", "IN operator is not supported")
	}

	deleteQueryMap := &DeleteUpdateQueryMap{
		Table:        deleteListener.Table,
		QueryType:    "DELETE",
		PartiQLQuery: query,
	}

	// Populate deleteQueryMap.Clauses from deleteListener.Where
	if len(deleteListener.Where) > 0 {
		for _, cond := range deleteListener.Where {
			deleteQueryMap.Clauses = append(deleteQueryMap.Clauses, Clause{
				Column:   cond.Column,
				Operator: cond.Operator,
				Value:    cond.Value,
			})
		}
	}
	spannerQuery, err := CreateSpannerDeleteQuery(deleteListener.Table, deleteQueryMap.Clauses)
	if err != nil {
		return nil, err
	}
	deleteQueryMap.SpannerQuery = spannerQuery
	return deleteQueryMap, nil
}

// CreateSpannerDeleteQuery generates a parameterized, backtick-quoted Spanner DELETE statement.
func CreateSpannerDeleteQuery(table string, clauses []Clause) (string, error) {
	whereClause, err := buildWhereClause(clauses)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("DELETE FROM `%s`%s;", table, whereClause), nil
}

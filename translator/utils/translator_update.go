package translator

import (
	"fmt"
	"strings"

	"github.com/antlr4-go/antlr/v4"
	"github.com/cloudspannerecosystem/dynamodb-adapter/pkg/errors"
	"github.com/cloudspannerecosystem/dynamodb-adapter/third_party/amazon_apache/translator/PartiQLParser/parser"
)

type syntaxErrorListener struct {
	*antlr.DefaultErrorListener
	errors []string
}

func (l *syntaxErrorListener) SyntaxError(_ antlr.Recognizer, _ interface{}, line, column int, msg string, _ antlr.RecognitionException) {
	l.errors = append(l.errors, fmt.Sprintf("line %d:%d %s", line, column, msg))
}

func parsePartiQL(query string) (parser.IRootContext, error) {
	errListener := &syntaxErrorListener{DefaultErrorListener: antlr.NewDefaultErrorListener()}

	lexer := parser.NewPartiQLLexer(antlr.NewInputStream(query))
	lexer.RemoveErrorListeners()
	lexer.AddErrorListener(errListener)

	stream := antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel)
	p := parser.NewPartiQLParser(stream)
	p.RemoveErrorListeners()
	p.AddErrorListener(errListener)

	tree := p.Root()
	if len(errListener.errors) > 0 {
		return nil, errors.New("ValidationException", "invalid PartiQL syntax: "+strings.Join(errListener.errors, "; "))
	}
	return tree, nil
}

// Methods for UPDATE Listener
func (l *UpdateQueryListener) EnterUpdateClause(ctx *parser.UpdateClauseContext) {
	if ctx == nil || ctx.TableBaseReference() == nil {
		return
	}
	l.Table = ctx.TableBaseReference().GetText()
}

func (l *UpdateQueryListener) EnterSetCommand(ctx *parser.SetCommandContext) {
	if ctx == nil {
		return
	}
	for _, setAssign := range ctx.AllSetAssignment() {
		if setAssign == nil || setAssign.PathSimple() == nil || setAssign.Expr() == nil {
			continue
		}
		column := setAssign.PathSimple().GetText()
		value := setAssign.Expr().GetText()

		l.SetClauses = append(l.SetClauses, SetClause{
			Column:   column,
			Operator: "=",
			Value:    value,
		})
	}
}

func (l *UpdateQueryListener) EnterPredicateComparison(ctx *parser.PredicateComparisonContext) {
	if ctx == nil || ctx.GetLhs() == nil || ctx.GetOp() == nil || ctx.GetRhs() == nil {
		return
	}
	column := ctx.GetLhs().GetText()
	operator := ctx.GetOp().GetText()
	value := ctx.GetRhs().GetText()

	condition := Condition{
		Column:   column,
		Operator: operator,
		Value:    value,
	}

	// Check logical operator from parent context node
	if parent, ok := ctx.GetParent().(antlr.ParserRuleContext); ok {
		switch parent.(type) {
		case *parser.ExprAndContext:
			condition.LogicOp = "AND"
		case *parser.ExprOrContext:
			condition.LogicOp = "OR"
		}
	}

	l.Where = append(l.Where, condition)
}

func (l *UpdateQueryListener) EnterPredicateIn(ctx *parser.PredicateInContext) {
	l.hasIn = true
}

func (l *UpdateQueryListener) EnterExprAnd(ctx *parser.ExprAndContext) {
}

func (l *UpdateQueryListener) EnterExprOr(ctx *parser.ExprOrContext) {
}

func (t *Translator) ToSpannerUpdate(query string) (*DeleteUpdateQueryMap, error) {
	tree, err := parsePartiQL(query)
	if err != nil {
		return nil, err
	}

	updateListener := &UpdateQueryListener{}
	antlr.ParseTreeWalkerDefault.Walk(updateListener, tree)
	if updateListener.hasIn {
		return nil, errors.New("ValidationException", "IN operator is not supported")
	}

	updateQueryMap := &DeleteUpdateQueryMap{
		Table:        updateListener.Table,
		PartiQLQuery: query,
		QueryType:    "UPDATE",
	}
	for _, clause := range updateListener.SetClauses {
		updateQueryMap.UpdateSetValues = append(updateQueryMap.UpdateSetValues, UpdateSetValue{
			Column:   clause.Column,
			Operator: clause.Operator,
			Value:    clause.Value,
		})
	}
	if len(updateListener.Where) > 0 {
		for i := range updateListener.Where {
			updateQueryMap.Clauses = append(updateQueryMap.Clauses, Clause{
				Column:   updateListener.Where[i].Column,
				Operator: updateListener.Where[i].Operator,
				Value:    updateListener.Where[i].Value,
			})
		}
	}
	spannerQuery, err := FormSpannerUpdateQuery(updateQueryMap)
	if err != nil {
		return nil, err
	}
	updateQueryMap.SpannerQuery = spannerQuery
	return updateQueryMap, nil
}

// FormSpannerUpdateQuery builds a parameterized, backtick-quoted Spanner UPDATE statement.
func FormSpannerUpdateQuery(updateQueryMap *DeleteUpdateQueryMap) (string, error) {
	whereClause, err := buildWhereClause(updateQueryMap.Clauses)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("UPDATE `%s`%s%s;", updateQueryMap.Table, buildSetValues(updateQueryMap.UpdateSetValues), whereClause), nil
}

func buildSetValues(updateSetValues []UpdateSetValue) string {
	var parts []string
	for i, val := range updateSetValues {
		parts = append(parts, fmt.Sprintf("`%s` = @set_%d", val.Column, i))
	}
	if len(parts) == 0 {
		return ""
	}
	return " SET " + strings.Join(parts, " , ")
}

func buildWhereClause(clauses []Clause) (string, error) {
	var parts []string
	for i, val := range clauses {
		switch val.Operator {
		case "=", "!=", "<>", "<", "<=", ">", ">=":
		default:
			return "", errors.New("ValidationException", fmt.Sprintf("unsupported operator: %s", val.Operator))
		}
		parts = append(parts, fmt.Sprintf("`%s` %s @where_%d", val.Column, val.Operator, i))
	}
	if len(parts) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(parts, " AND "), nil
}

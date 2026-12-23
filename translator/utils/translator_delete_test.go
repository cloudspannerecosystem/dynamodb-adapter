package translator

import (
	"testing"

	"github.com/cloudspannerecosystem/dynamodb-adapter/third_party/amazon_apache/translator/PartiQLParser/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestToSpannerDelete(t *testing.T) {
	tr := &Translator{}

	tests := []struct {
		name            string
		query           string
		expectedTable   string
		expectedClauses []Clause
		expectedSQL     string
	}{
		{
			name:          "Simple delete with condition",
			query:         "DELETE FROM employee WHERE age > 30;",
			expectedTable: "employee",
			expectedClauses: []Clause{
				{Column: "age", Operator: ">", Value: "30"},
			},
			expectedSQL: "DELETE FROM `employee` WHERE `age` > @where_0;",
		},
		{
			name:          "Repeated WHERE column emits distinct placeholders",
			query:         "DELETE FROM employee WHERE age >= 10 AND age <= 20",
			expectedTable: "employee",
			expectedClauses: []Clause{
				{Column: "age", Operator: ">=", Value: "10"},
				{Column: "age", Operator: "<=", Value: "20"},
			},
			expectedSQL: "DELETE FROM `employee` WHERE `age` >= @where_0 AND `age` <= @where_1;",
		},
		{
			name:          "Trailing backslash string literal is parameterized",
			query:         `DELETE FROM employee WHERE a = 'x\' AND b = 'c'`,
			expectedTable: "employee",
			expectedClauses: []Clause{
				{Column: "a", Operator: "=", Value: `'x\'`},
				{Column: "b", Operator: "=", Value: `'c'`},
			},
			expectedSQL: "DELETE FROM `employee` WHERE `a` = @where_0 AND `b` = @where_1;",
		},
		{
			name:          "Parameterized delete",
			query:         "DELETE FROM employee WHERE emp_id = ?",
			expectedTable: "employee",
			expectedClauses: []Clause{
				{Column: "emp_id", Operator: "=", Value: "?"},
			},
			expectedSQL: "DELETE FROM `employee` WHERE `emp_id` = @where_0;",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deleteQueryMap, err := tr.ToSpannerDelete(tt.query)
			require.NoError(t, err)

			assert.Equal(t, tt.expectedTable, deleteQueryMap.Table)
			assert.Equal(t, tt.expectedClauses, deleteQueryMap.Clauses)
			assert.Equal(t, tt.expectedSQL, deleteQueryMap.SpannerQuery)
		})
	}
}

func TestToSpannerDelete_Errors(t *testing.T) {
	tr := &Translator{}
	tests := []struct {
		name  string
		query string
	}{
		{"Malformed syntax", "DELETE FROM"},
		{"Trailing WHERE without predicate", "DELETE FROM employee WHERE"},
		{"Unclosed string literal", "DELETE FROM employee WHERE id = '1"},
		{"Trailing extra statement", "DELETE FROM employee WHERE id = '1'; SELECT 1"},
		{"IN operator rejected", "DELETE FROM employee WHERE emp_id IN ('E001', 'E002')"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tr.ToSpannerDelete(tt.query)
			require.Error(t, err)
			assert.Nil(t, got)
			assert.Equal(t, "ValidationException", err.Error())
		})
	}
}

func TestDeleteListenerNilGuards(t *testing.T) {
	l := &DeleteQueryListener{}
	assert.NotPanics(t, func() {
		l.EnterDeleteCommand(nil)
		l.EnterDeleteCommand(&parser.DeleteCommandContext{})
		l.EnterPredicateComparison(nil)
		l.EnterPredicateComparison(&parser.PredicateComparisonContext{})
	})
}

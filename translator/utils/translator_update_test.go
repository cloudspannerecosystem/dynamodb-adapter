package translator

import (
	"testing"

	"github.com/cloudspannerecosystem/dynamodb-adapter/third_party/amazon_apache/translator/PartiQLParser/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestToSpannerUpdate(t *testing.T) {
	query := "UPDATE employee SET status = 'active', address = 'new address', age = 31 WHERE emp_id = 'eqi';"

	tr := &Translator{}
	updateQueryMap, err := tr.ToSpannerUpdate(query)
	require.NoError(t, err)

	assert.Equal(t, "employee", updateQueryMap.Table)
	assert.Equal(t, "UPDATE", updateQueryMap.QueryType)
	assert.Equal(t, []UpdateSetValue{
		{Column: "status", Operator: "=", Value: "'active'"},
		{Column: "address", Operator: "=", Value: "'new address'"},
		{Column: "age", Operator: "=", Value: "31"},
	}, updateQueryMap.UpdateSetValues)
	assert.Equal(t, []Clause{
		{Column: "emp_id", Operator: "=", Value: "'eqi'"},
	}, updateQueryMap.Clauses)
	assert.Equal(t, "UPDATE `employee` SET `status` = @set_0 , `address` = @set_1 , `age` = @set_2 WHERE `emp_id` = @where_0;", updateQueryMap.SpannerQuery)
}

func TestToSpannerUpdate_ValidCases(t *testing.T) {
	tr := &Translator{}
	tests := []struct {
		name        string
		query       string
		wantSQL     string
		wantClauses []Clause
	}{
		{
			name:    "Same column in SET and WHERE uses distinct placeholders",
			query:   "UPDATE employee SET status = ? WHERE status = ?",
			wantSQL: "UPDATE `employee` SET `status` = @set_0 WHERE `status` = @where_0;",
			wantClauses: []Clause{
				{Column: "status", Operator: "=", Value: "?"},
			},
		},
		{
			name:    "Repeated WHERE column with range operators",
			query:   "UPDATE employee SET status = 'senior' WHERE age >= 10 AND age <= 20",
			wantSQL: "UPDATE `employee` SET `status` = @set_0 WHERE `age` >= @where_0 AND `age` <= @where_1;",
			wantClauses: []Clause{
				{Column: "age", Operator: ">=", Value: "10"},
				{Column: "age", Operator: "<=", Value: "20"},
			},
		},
		{
			name:    "All allowed comparison operators",
			query:   "UPDATE employee SET status = ? WHERE a = 1 AND b != 2 AND c <> 3 AND d < 4 AND e <= 5 AND f > 6 AND g >= 7",
			wantSQL: "UPDATE `employee` SET `status` = @set_0 WHERE `a` = @where_0 AND `b` != @where_1 AND `c` <> @where_2 AND `d` < @where_3 AND `e` <= @where_4 AND `f` > @where_5 AND `g` >= @where_6;",
			wantClauses: []Clause{
				{Column: "a", Operator: "=", Value: "1"},
				{Column: "b", Operator: "!=", Value: "2"},
				{Column: "c", Operator: "<>", Value: "3"},
				{Column: "d", Operator: "<", Value: "4"},
				{Column: "e", Operator: "<=", Value: "5"},
				{Column: "f", Operator: ">", Value: "6"},
				{Column: "g", Operator: ">=", Value: "7"},
			},
		},
		{
			name:    "Trailing backslash in PartiQL string literal stays out of SQL",
			query:   `UPDATE employee SET status = 'ok' WHERE a = 'x\' AND b = 'c'`,
			wantSQL: "UPDATE `employee` SET `status` = @set_0 WHERE `a` = @where_0 AND `b` = @where_1;",
			wantClauses: []Clause{
				{Column: "a", Operator: "=", Value: `'x\'`},
				{Column: "b", Operator: "=", Value: `'c'`},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tr.ToSpannerUpdate(tt.query)
			require.NoError(t, err)
			assert.Equal(t, tt.wantSQL, got.SpannerQuery)
			assert.Equal(t, tt.wantClauses, got.Clauses)
		})
	}
}

func TestToSpannerUpdate_Errors(t *testing.T) {
	tr := &Translator{}
	tests := []struct {
		name  string
		query string
	}{
		{"Malformed syntax missing SET", "UPDATE employee"},
		{"Malformed syntax missing value", "UPDATE employee SET status ="},
		{"Unclosed string literal", "UPDATE employee SET status = 'active"},
		{"Trailing statement", "UPDATE employee SET status = 'a' WHERE id = '1'; DELETE FROM employee"},
		{"IN operator rejected", "UPDATE employee SET status = 'active' WHERE emp_id IN ('E001', 'E002')"},
		{"NOT IN operator rejected", "UPDATE employee SET status = 'active' WHERE emp_id NOT IN ('E001')"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tr.ToSpannerUpdate(tt.query)
			require.Error(t, err)
			assert.Nil(t, got)
			assert.Equal(t, "ValidationException", err.Error())
		})
	}
}

func TestFormSpannerUpdateQuery(t *testing.T) {
	tests := []struct {
		name           string
		updateQueryMap DeleteUpdateQueryMap
		expectedQuery  string
		expectErr      bool
	}{
		{
			name: "Basic Update Query with Where Clause",
			updateQueryMap: DeleteUpdateQueryMap{
				Table: "employee",
				UpdateSetValues: []UpdateSetValue{
					{Column: "status", Value: "'active'"},
					{Column: "age", Value: "31"},
				},
				Clauses: []Clause{
					{Column: "emp_id", Operator: "=", Value: "'E001'"},
				},
			},
			expectedQuery: "UPDATE `employee` SET `status` = @set_0 , `age` = @set_1 WHERE `emp_id` = @where_0;",
		},
		{
			name: "Update Query without Where Clause",
			updateQueryMap: DeleteUpdateQueryMap{
				Table: "employee",
				UpdateSetValues: []UpdateSetValue{
					{Column: "status", Value: "'inactive'"},
				},
				Clauses: []Clause{},
			},
			expectedQuery: "UPDATE `employee` SET `status` = @set_0;",
		},
		{
			name: "Update Query with IN Clause rejected",
			updateQueryMap: DeleteUpdateQueryMap{
				Table: "employee",
				UpdateSetValues: []UpdateSetValue{
					{Column: "status", Value: "'active'"},
				},
				Clauses: []Clause{
					{Column: "emp_id", Operator: "IN", Value: "'E001', 'E002'"},
				},
			},
			expectErr: true,
		},
		{
			name: "Update Query with disallowed operator rejected",
			updateQueryMap: DeleteUpdateQueryMap{
				Table: "employee",
				UpdateSetValues: []UpdateSetValue{
					{Column: "status", Value: "'active'"},
				},
				Clauses: []Clause{
					{Column: "emp_id", Operator: "LIKE", Value: "'E%'"},
				},
			},
			expectErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			query, err := FormSpannerUpdateQuery(&tt.updateQueryMap)
			if tt.expectErr {
				require.Error(t, err)
				assert.Equal(t, "ValidationException", err.Error())
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.expectedQuery, query)
		})
	}
}

func TestUpdateListenerNilGuards(t *testing.T) {
	l := &UpdateQueryListener{}
	assert.NotPanics(t, func() {
		l.EnterUpdateClause(nil)
		l.EnterUpdateClause(&parser.UpdateClauseContext{})
		l.EnterSetCommand(nil)
		l.EnterSetCommand(&parser.SetCommandContext{})
		l.EnterPredicateComparison(nil)
		l.EnterPredicateComparison(&parser.PredicateComparisonContext{})
	})
}

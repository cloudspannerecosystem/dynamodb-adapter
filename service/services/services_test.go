// Copyright 2020 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package services

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"cloud.google.com/go/spanner"
	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/cloudspannerecosystem/dynamodb-adapter/models"
	"github.com/cloudspannerecosystem/dynamodb-adapter/storage"
	translator "github.com/cloudspannerecosystem/dynamodb-adapter/translator/utils"
	"github.com/cloudspannerecosystem/dynamodb-adapter/utils"
	"github.com/stretchr/testify/mock"
	"gopkg.in/go-playground/assert.v1"
)

func init() {
	models.TableColumnMap = map[string][]string{
		"testTable": {"first", "second", "third", "fourth"},
	}
}
func Test_getSpannerProjections(t *testing.T) {

	tests := []struct {
		testName                 string
		projectionExpression     string
		table                    string
		expressionAttributeNames map[string]string
		want                     []string
	}{
		{
			"empty projectionExpression",
			"",
			"testTable",
			nil,
			nil,
		},
		{
			"Empty expressionAttributeNames",
			"#f, second, third",
			"testTable",
			nil,
			[]string{"second", "third"},
		},
		{
			"wrong expressionAttributeNames present",
			"#f, second, third",
			"testTable",
			map[string]string{"#f": "fir"},
			[]string{"second", "third"},
		},
		{
			"correct expressionAttributeNames present",
			"#f, second, third",
			"testTable",
			map[string]string{"#f": "first"},
			[]string{"first", "second", "third"},
		},
		{
			"only projectionExpression",
			"first, second, third",
			"testTable",
			nil,
			[]string{"first", "second", "third"},
		},
		{
			"wrong projectionExpression",
			"firs, secod, thir",
			"testTable",
			nil,
			[]string{},
		},
		{
			"wrong table",
			"first, second, third",
			"testTabl",
			nil,
			[]string{},
		},
	}

	for _, tc := range tests {
		got := getSpannerProjections(tc.projectionExpression, tc.table, tc.expressionAttributeNames)
		assert.Equal(t, got, tc.want)
	}
}

func Test_createSpannerQuery(t *testing.T) {

	tests := []struct {
		testName     string
		queryModel   *models.Query
		partionkey   string
		primaryKey   string
		secondaryKey string
		want1        spanner.Statement
		want2        []string
		want3        bool
		want4        int64
	}{
		{
			"empty queryModel",
			nil,
			"first",
			"first",
			"second",
			spanner.Statement{},
			[]string{},
			false,
			0,
		},
		{
			"queryModel is present but without projectionExpression",
			&models.Query{
				TableName: "testTable",
			},
			"first",
			"first",
			"second",
			spanner.Statement{
				SQL:    "SELECT testTable.`first`,testTable.`second`,testTable.`third`,testTable.`fourth` FROM testTable WHERE second is not null  ORDER BY second DESC  LIMIT 5000 ",
				Params: make(map[string]interface{}),
			},
			[]string{"first", "second", "third", "fourth"},
			false,
			0,
		},
		{
			"queryModel is present but with projectionExpression",
			&models.Query{
				TableName:            "testTable",
				ProjectionExpression: "first, second",
			},
			"first",
			"first",
			"second",
			spanner.Statement{
				SQL:    "SELECT testTable.`first`,testTable.`second` FROM testTable WHERE second is not null  ORDER BY second DESC  LIMIT 5000 ",
				Params: make(map[string]interface{}),
			},
			[]string{"first", "second"},
			false,
			0,
		},
		{
			"queryModel is present but with projectionExpression & ExpressionAttributeNames",
			&models.Query{
				TableName:                "testTable",
				ProjectionExpression:     "#f, second",
				ExpressionAttributeNames: map[string]string{"#f": "first"},
			},
			"first",
			"first",
			"second",
			spanner.Statement{
				SQL:    "SELECT testTable.`first`,testTable.`second` FROM testTable WHERE second is not null  ORDER BY second DESC  LIMIT 5000 ",
				Params: make(map[string]interface{}),
			},
			[]string{"first", "second"},
			false,
			0,
		},
		{
			"queryModel is present but with projectionExpression & wrong ExpressionAttributeNames",
			&models.Query{
				TableName:                "testTable",
				ProjectionExpression:     "#f, second",
				ExpressionAttributeNames: map[string]string{"#fir": "first"},
			},
			"first",
			"first",
			"second",
			spanner.Statement{
				SQL:    "SELECT testTable.`second`,testTable.`first` FROM testTable WHERE second is not null  ORDER BY second DESC  LIMIT 5000 ",
				Params: make(map[string]interface{}),
			},
			[]string{"second", "first"},
			false,
			0,
		},
		{
			"only count",
			&models.Query{
				TableName:                "testTable",
				ProjectionExpression:     "#f, second",
				ExpressionAttributeNames: map[string]string{"#f": "first"},
				OnlyCount:                true,
			},
			"first",
			"first",
			"second",
			spanner.Statement{
				SQL:    "SELECT COUNT(first) AS count FROM testTable WHERE second is not null  ",
				Params: make(map[string]interface{}),
			},
			[]string{"count"},
			true,
			0,
		},
		{
			"with offset",
			&models.Query{
				TableName:                "testTable",
				ProjectionExpression:     "#f, second",
				ExpressionAttributeNames: map[string]string{"#f": "first"},
				StartFrom: map[string]interface{}{
					"offset": float64(10),
				},
			},
			"first",
			"first",
			"second",
			spanner.Statement{
				SQL:    "SELECT testTable.`first`,testTable.`second` FROM testTable WHERE second is not null  ORDER BY second DESC  LIMIT 5000  OFFSET 10",
				Params: make(map[string]interface{}),
			},
			[]string{"first", "second"},
			false,
			10,
		},
		{
			"with offset other than float64",
			&models.Query{
				TableName:                "testTable",
				ProjectionExpression:     "#f, second",
				ExpressionAttributeNames: map[string]string{"#f": "first"},
				StartFrom: map[string]interface{}{
					"offset": 10,
				},
			},
			"first",
			"first",
			"second",
			spanner.Statement{
				SQL:    "SELECT testTable.`first`,testTable.`second` FROM testTable WHERE second is not null  ORDER BY second DESC  LIMIT 5000 ",
				Params: make(map[string]interface{}),
			},
			[]string{"first", "second"},
			false,
			0,
		},
		{
			"range expression present",
			&models.Query{
				TableName:                "testTable",
				ProjectionExpression:     "#f, second",
				ExpressionAttributeNames: map[string]string{"#f": "first"},
				RangeExp:                 "first > :val1",
				RangeValMap: map[string]interface{}{
					":val1": float64(5),
				},
			},
			"first",
			"first",
			"second",
			spanner.Statement{
				SQL: "SELECT testTable.`first`,testTable.`second` FROM testTable WHERE second is not null  AND first > @rangeExp1 ORDER BY second DESC  LIMIT 5000 ",
				Params: map[string]interface{}{
					"rangeExp1": float64(5),
				},
			},
			[]string{"first", "second"},
			false,
			0,
		},
		{
			"filter expression present",
			&models.Query{
				TableName:                "testTable",
				ProjectionExpression:     "#f, second",
				ExpressionAttributeNames: map[string]string{"#f": "first"},
				FilterExp:                "fourth > :val1",
				RangeValMap: map[string]interface{}{
					":val1": float64(5),
				},
			},
			"first",
			"first",
			"second",
			spanner.Statement{
				SQL: "SELECT testTable.`first`,testTable.`second` FROM testTable WHERE second is not null  AND fourth > @filterExp1 ORDER BY second DESC  LIMIT 5000 ",
				Params: map[string]interface{}{
					"filterExp1": float64(5),
				},
			},
			[]string{"first", "second"},
			false,
			0,
		},
		{
			"filter & range expression both present",
			&models.Query{
				TableName:                "testTable",
				ProjectionExpression:     "#f, second",
				ExpressionAttributeNames: map[string]string{"#f": "first"},
				FilterExp:                "fourth > :val1",
				RangeExp:                 "first > :val2",
				RangeValMap: map[string]interface{}{
					":val1": float64(5),
					":val2": float64(4),
				},
			},
			"first",
			"first",
			"second",
			spanner.Statement{
				SQL: "SELECT testTable.`first`,testTable.`second` FROM testTable WHERE second is not null  AND first > @rangeExp1 AND fourth > @filterExp1 ORDER BY second DESC  LIMIT 5000 ",
				Params: map[string]interface{}{
					"filterExp1": float64(5),
					"rangeExp1":  float64(4),
				},
			},
			[]string{"first", "second"},
			false,
			0,
		},
		{
			"limit present",
			&models.Query{
				TableName:                "testTable",
				ProjectionExpression:     "#f, second",
				ExpressionAttributeNames: map[string]string{"#f": "first"},
				FilterExp:                "fourth > :val1",
				RangeExp:                 "first > :val2",
				RangeValMap: map[string]interface{}{
					":val1": float64(5),
					":val2": float64(4),
				},
				Limit: 100,
			},
			"first",
			"first",
			"second",
			spanner.Statement{
				SQL: "SELECT testTable.`first`,testTable.`second` FROM testTable WHERE second is not null  AND first > @rangeExp1 AND fourth > @filterExp1 ORDER BY second DESC  LIMIT 100",
				Params: map[string]interface{}{
					"filterExp1": float64(5),
					"rangeExp1":  float64(4),
				},
			},
			[]string{"first", "second"},
			false,
			0,
		},
	}

	for _, tc := range tests {
		got1, got2, got3, got4, _, _ := createSpannerQuery(tc.queryModel, tc.partionkey, tc.primaryKey, tc.secondaryKey)

		assert.Equal(t, got1, tc.want1)
		assert.Equal(t, got2, tc.want2)
		assert.Equal(t, got3, tc.want3)
		assert.Equal(t, got4, tc.want4)
	}
}

func Test_parseSpannerColumns(t *testing.T) {
	tests := []struct {
		testName     string
		queryModel   *models.Query
		partitionkey string
		primaryKey   string
		secondaryKey string
		want1        []string
		want2        string
		want3        bool
	}{
		{
			"empty queryModel",
			nil,
			"",
			"",
			"",
			[]string{},
			"",
			false,
		},
		{
			"onlyCount present",
			&models.Query{
				OnlyCount: true,
			},
			"first",
			"first",
			"second",
			[]string{"count"},
			"COUNT(first) AS count",
			true,
		},
		{
			"Empty Query Model",
			&models.Query{},
			"first",
			"first",
			"second",
			nil,
			"",
			false,
		},
		{
			"Only table Name present",
			&models.Query{
				TableName: "testTable",
			},
			"first",
			"first",
			"second",
			[]string{"first", "second", "third", "fourth"},
			"testTable.`first`,testTable.`second`,testTable.`third`,testTable.`fourth`",
			false,
		},
		{
			"table with projection expression",
			&models.Query{
				TableName:            "testTable",
				ProjectionExpression: "first, third, fourth",
			},
			"first",
			"first",
			"second",
			[]string{"first", "third", "fourth", "second"},
			"testTable.`first`,testTable.`third`,testTable.`fourth`,testTable.`second`",
			false,
		},
		{
			"table with wrong projection expression",
			&models.Query{
				TableName:            "testTable",
				ProjectionExpression: "first, second , third, four",
			},
			"first",
			"first",
			"second",
			[]string{"first", "second", "third"},
			"testTable.`first`,testTable.`second`,testTable.`third`",
			false,
		},
		{
			"projectionexpression & ExpressionAttributeNames both present",
			&models.Query{
				TableName:            "testTable",
				ProjectionExpression: "first, #s, third",
				ExpressionAttributeNames: map[string]string{
					"#s": "second",
				},
			},
			"first",
			"first",
			"second",
			[]string{"first", "second", "third"},
			"testTable.`first`,testTable.`second`,testTable.`third`",
			false,
		},
		{
			"projectionexpression & ExpressionAttributeNames both present",
			&models.Query{
				TableName:            "testTable",
				ProjectionExpression: "first, #s, third, #fr",
				ExpressionAttributeNames: map[string]string{
					"#s":  "second",
					"#fr": "fourth",
				},
			},
			"first",
			"first",
			"second",
			[]string{"first", "second", "third", "fourth"},
			"testTable.`first`,testTable.`second`,testTable.`third`,testTable.`fourth`",
			false,
		},
	}

	for _, tc := range tests {
		got1, got2, got3, _ := parseSpannerColumns(tc.queryModel, tc.partitionkey, tc.primaryKey, tc.secondaryKey)

		assert.Equal(t, got1, tc.want1)
		assert.Equal(t, got2, tc.want2)
		assert.Equal(t, got3, tc.want3)
	}
}

func Test_parseSpannerTableName(t *testing.T) {
	tests := []struct {
		testName   string
		queryModel *models.Query
		want       string
	}{
		{
			"Empty Query model",
			&models.Query{},
			"",
		},
		{
			"TableName present",
			&models.Query{
				TableName: "testTable",
			},
			"testTable",
		},
		{
			"IndexName passed",
			&models.Query{
				TableName: "testTable",
				IndexName: "SecondaryIndex",
			},
			"testTable@{FORCE_INDEX=SecondaryIndex}",
		},
	}

	for _, tc := range tests {
		got := parseSpannerTableName(tc.queryModel)
		assert.Equal(t, got, tc.want)
	}
}

func Test_parseSpannerCondition(t *testing.T) {
	tests := []struct {
		testName   string
		queryModel *models.Query
		pKey       string
		sKey       string
		want1      string
		want2      map[string]interface{}
	}{
		{
			"Empty Query model",
			&models.Query{},
			"",
			"",
			" ",
			make(map[string]interface{}),
		},
		{
			"queryModel with only tableName",
			&models.Query{
				TableName: "testTable",
			},
			"first",
			"second",
			"WHERE second is not null ",
			make(map[string]interface{}),
		},
		{
			"rangeExpression present",
			&models.Query{
				TableName: "testTable",
				RangeExp:  "first = :val1",
				RangeValMap: map[string]interface{}{
					":val1": float64(61),
				},
			},
			"first",
			"second",
			"WHERE second is not null  AND first = @rangeExp1",
			map[string]interface{}{
				"rangeExp1": float64(61),
			},
		},
		{
			"FilterExpression present",
			&models.Query{
				TableName: "testTable",
				FilterExp: "fourth = :val1",
				RangeValMap: map[string]interface{}{
					":val1": float64(61),
				},
			},
			"first",
			"second",
			"WHERE second is not null  AND fourth = @filterExp1",
			map[string]interface{}{
				"filterExp1": float64(61),
			},
		},
		{
			"FilterExpression & range both present",
			&models.Query{
				TableName: "testTable",
				RangeExp:  "fourth = :val1",
				FilterExp: "fourth = :val2",
				RangeValMap: map[string]interface{}{
					":val1": float64(61),
					":val2": float64(34),
				},
			},
			"first",
			"second",
			"WHERE second is not null  AND fourth = @rangeExp1 AND fourth = @filterExp1",
			map[string]interface{}{
				"filterExp1": float64(34),
				"rangeExp1":  float64(61),
			},
		},
	}

	for _, tc := range tests {
		got1, got2, _ := parseSpannerCondition(tc.queryModel, tc.pKey, tc.sKey)
		assert.Equal(t, got1, tc.want1)
		assert.Equal(t, got2, tc.want2)
	}
}

func Test_parseOffset(t *testing.T) {
	tests := []struct {
		testName   string
		queryModel *models.Query
		want1      string
		want2      int64
	}{
		{
			"Empty Query Model",
			&models.Query{},
			"",
			0,
		},
		{
			"StartFrom object present",
			&models.Query{
				StartFrom: map[string]interface{}{
					"offset": float64(10),
				},
			},
			" OFFSET 10",
			10,
		},
		{
			"StartFrom without float64 value",
			&models.Query{
				StartFrom: map[string]interface{}{
					"offset": 10,
				},
			},
			"",
			0,
		},
	}

	for _, tc := range tests {
		got1, got2 := parseOffset(tc.queryModel)
		assert.Equal(t, got1, tc.want1)
		assert.Equal(t, got2, tc.want2)
	}
}

func Test_parseSpannerSorting(t *testing.T) {
	tests := []struct {
		testName     string
		query        *models.Query
		isCountQuery bool
		pKey         string
		sKey         string
		want         string
	}{
		{
			"empty Query & skey",
			&models.Query{},
			false,
			"",
			"",
			" ",
		},
		{
			"empty Query but skey present",
			&models.Query{},
			false,
			"first",
			"second",
			" ORDER BY second DESC ",
		},
		{
			"empty Query but skey present",
			&models.Query{
				SortAscending: true,
			},
			false,
			"first",
			"second",
			" ORDER BY second ASC ",
		},
		{
			"isCountQuery is true",
			&models.Query{
				SortAscending: true,
			},
			true,
			"first",
			"second",
			" ",
		},
	}

	for _, tc := range tests {
		got := parseSpannerSorting(tc.query, tc.isCountQuery, tc.pKey, tc.sKey)
		assert.Equal(t, got, tc.want)
	}

}

func Test_parseLimit(t *testing.T) {
	tests := []struct {
		testName     string
		queryModel   *models.Query
		isCountQuery bool
		want         string
	}{
		{
			"Empty Query Model",
			&models.Query{},
			false,
			" LIMIT 5000 ",
		},
		{
			"isCountQuery is true",
			&models.Query{},
			true,
			"",
		},
		{
			"custom Limit testcase",
			&models.Query{
				Limit: 100,
			},
			false,
			" LIMIT 100",
		},
		{
			"custom Limit with isCountQuery is true testcase",
			&models.Query{
				Limit: 100,
			},
			true,
			"",
		},
	}

	for _, tc := range tests {
		got := parseLimit(tc.queryModel, tc.isCountQuery)
		assert.Equal(t, got, tc.want)
	}

}

func TestTransactGetItems(t *testing.T) {
	ctx := context.Background()

	mockStorage := new(MockStorage)
	mockStorage.On("SpannerTransactGetItems",
		mock.Anything,
		map[string][]string{"test_table": {"emp_id", "name"}},
		mock.Anything,
		mock.Anything,
	).Return([]map[string]interface{}{
		{"emp_id": 1, "name": "John Doe"},
		{"emp_id": 2, "name": "Jane Doe"},
	}, nil)

	models.DbConfigMap = make(map[string]models.TableConfig)
	models.DbConfigMap["test_table"] = models.TableConfig{
		ActualTable:  "test_table",
		PartitionKey: "emp_id",
	}

	models.TableColumnMap = make(map[string][]string)
	models.TableColumnMap[utils.ChangeTableNameForSpanner("test_table")] = []string{"emp_id", "name"}

	s := &spannerService{st: mockStorage}
	tableProjectionCols := map[string][]string{"test_table": {"emp_id", "name"}}
	pValues := map[string]interface{}{"emp_id": 1}
	sValues := map[string]interface{}{}

	result, _ := s.TransactGetItem(ctx, tableProjectionCols, pValues, sValues)

	assert.Equal(t, 1, result[0]["emp_id"])
	assert.Equal(t, "John Doe", result[0]["name"])
	assert.Equal(t, 2, result[1]["emp_id"])
	assert.Equal(t, "Jane Doe", result[1]["name"])
}

func (m *MockStorage) SpannerTransactGetItems(ctx context.Context, tableProjectionCols map[string][]string, pValues map[string]interface{}, sValues map[string]interface{}) ([]map[string]interface{}, error) {
	args := m.Called(ctx, tableProjectionCols, pValues, sValues)
	return args.Get(0).([]map[string]interface{}), args.Error(1)
}

type MockStorage struct {
	mock.Mock
}

func (m *MockStorage) SpannerTransactWritePut(ctx context.Context, tableName string, putObj map[string]interface{}, e *models.Eval, expr *models.UpdateExpressionCondition, txn *spanner.ReadWriteTransaction, oldRes map[string]interface{}) (map[string]interface{}, *spanner.Mutation, error) {
	args := m.Called(ctx, tableName, putObj, e, expr, txn)
	return args.Get(0).(map[string]interface{}), args.Get(1).(*spanner.Mutation), args.Error(2)
}

func (m *MockStorage) SpannerGet(ctx context.Context, tableName string, pKeys, sKeys interface{}, projectionCols []string) (map[string]interface{}, map[string]interface{}, error) {
	args := m.Called(ctx, tableName, pKeys, sKeys, projectionCols)
	return args.Get(0).(map[string]interface{}), args.Get(1).(map[string]interface{}), args.Error(2)
}

func (m *MockStorage) TransactWriteSpannerDel(ctx context.Context, table string, n map[string]interface{}, eval *models.Eval, expr *models.UpdateExpressionCondition, txn *spanner.ReadWriteTransaction) (*spanner.Mutation, error) {
	args := m.Called(ctx, table, n, eval, expr, txn)
	return args.Get(0).(*spanner.Mutation), args.Error(1)
}

func (m *MockStorage) TransactWriteSpannerAdd(ctx context.Context, table string, n map[string]interface{}, eval *models.Eval, expr *models.UpdateExpressionCondition, txn *spanner.ReadWriteTransaction) (map[string]interface{}, *spanner.Mutation, error) {
	args := m.Called(ctx, table, n, eval, expr, txn)
	return args.Get(0).(map[string]interface{}), args.Get(1).(*spanner.Mutation), args.Error(2)
}

func (m *MockStorage) TransactWriteSpannerRemove(ctx context.Context, table string, n map[string]interface{}, eval *models.Eval, expr *models.UpdateExpressionCondition, colsToRemove []string, txn *spanner.ReadWriteTransaction) (*spanner.Mutation, error) {
	args := m.Called(ctx, table, n, eval, expr, txn)
	return args.Get(0).(*spanner.Mutation), args.Error(1)
}

type MockConfig struct{}

func (m *MockConfig) GetTableConf(tableName string) (models.TableConfig, error) {
	return models.TableConfig{ActualTable: tableName}, nil
}

func mockCreateConditionExpression(conditionExp string, expressionAttr map[string]interface{}) (*models.Eval, error) {
	return &models.Eval{}, nil
}

type MockServices struct {
	mock.Mock
}

func (m *MockStorage) GetSpannerClient() (*spanner.Client, error) {
	args := m.Called()
	client, _ := args.Get(0).(*spanner.Client)
	return client, args.Error(1)
}

func TestTransactWritePut(t *testing.T) {
	ctx := context.Background()
	mockTxn := &spanner.ReadWriteTransaction{}
	utils.CreateConditionExpressionFunc = mockCreateConditionExpression

	// Ensure the mock is reset after the test
	defer func() { utils.CreateConditionExpressionFunc = utils.CreateConditionExpression }()

	tableName := "TestTable"
	putObj := map[string]interface{}{"Name": "John"}
	oldRes := map[string]interface{}{"Age": 30}
	expr := &models.UpdateExpressionCondition{}
	conditionExp := "#age > :minAge"
	expressionAttr := map[string]interface{}{":minAge": 18}
	mockStorage := new(MockStorage)

	models.DbConfigMap = map[string]models.TableConfig{
		"TestTable": {
			ActualTable:  "TestTable",
			PartitionKey: "id",
		},
	}
	models.TableDDL = make(map[string]map[string]string)
	models.TableDDL["TestTable"] = map[string]string{
		"id":   "INT64",
		"Name": "STRING",
		"Age":  "INT64",
	}

	mockStorageInstance := &storage.Storage{}
	storage.SetStorageInstance(mockStorageInstance)

	mockStorage.On("SpannerTransactWritePut", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mockTxn).
		Return(map[string]interface{}{"Name": "John", "Age": 30}, &spanner.Mutation{}, nil)

	svc := &spannerService{
		st: mockStorage, // Assign the mock storage to the struct field
	}
	result, _, _ := svc.TransactWritePut(ctx, tableName, putObj, expr, conditionExp, expressionAttr, oldRes, mockTxn)

	expected := map[string]interface{}{
		"Name": "John",
		"Age":  30,
	}
	if !reflect.DeepEqual(result, expected) {
		t.Errorf("Expected result %+v, got %+v", expected, result)
	}

	mockStorage.AssertExpectations(t)
}

func TestTransactWriteDel(t *testing.T) {
	ctx := context.Background()
	mockTxn := &spanner.ReadWriteTransaction{}
	utils.CreateConditionExpressionFunc = mockCreateConditionExpression

	defer func() { utils.CreateConditionExpressionFunc = utils.CreateConditionExpression }()

	tableName := "TestTable"
	attrMap := map[string]interface{}{"id": 1}
	conditionExp := "#age > :minAge"
	expressionAttr := map[string]interface{}{":minAge": 18}
	expr := &models.UpdateExpressionCondition{}
	mockStorage := new(MockStorage)

	models.DbConfigMap = map[string]models.TableConfig{
		"TestTable": {
			ActualTable:  "TestTable",
			PartitionKey: "id",
		},
	}

	mockStorage.On("TransactWriteSpannerDel", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mockTxn).
		Return(&spanner.Mutation{}, nil)
	mockStorage.On("SpannerGet", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(map[string]interface{}{"Age": 30, "Name": "John"}, map[string]interface{}{}, nil)

	svc := &spannerService{st: mockStorage}
	result, _, _ := svc.TransactWriteDel(ctx, tableName, attrMap, conditionExp, expressionAttr, expr, mockTxn)

	expected := map[string]interface{}{"Age": 30, "Name": "John"}
	if !reflect.DeepEqual(result, expected) {
		t.Errorf("Expected result %+v, got %+v", expected, result)
	}

	mockStorage.AssertExpectations(t)
}

func TestTransactWriteAdd(t *testing.T) {
	ctx := context.Background()
	mockTxn := &spanner.ReadWriteTransaction{}
	utils.CreateConditionExpressionFunc = mockCreateConditionExpression
	defer func() { utils.CreateConditionExpressionFunc = utils.CreateConditionExpression }()

	tableName := "TestTable"
	attrMap := map[string]interface{}{"Name": "John"}
	oldRes := map[string]interface{}{"Age": 30}
	conditionExp := "#age > :minAge"
	expressionAttr := map[string]interface{}{":minAge": 18}
	expr := &models.UpdateExpressionCondition{}
	mockStorage := new(MockStorage)

	mockStorage.On("TransactWriteSpannerAdd", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mockTxn).
		Return(map[string]interface{}{"Name": "John"}, &spanner.Mutation{}, nil)

	svc := &spannerService{st: mockStorage}
	result, _, _ := svc.TransactWriteAdd(ctx, tableName, attrMap, conditionExp, attrMap, expressionAttr, expr, oldRes, mockTxn)

	expected := map[string]interface{}{"Name": "John", "Age": 30}
	if !reflect.DeepEqual(result, expected) {
		t.Errorf("Expected result %+v, got %+v", expected, result)
	}

	mockStorage.AssertExpectations(t)
}

func TestTransactWriteRemove(t *testing.T) {
	ctx := context.Background()
	mockTxn := &spanner.ReadWriteTransaction{}
	utils.CreateConditionExpressionFunc = mockCreateConditionExpression
	defer func() { utils.CreateConditionExpressionFunc = utils.CreateConditionExpression }()

	tableName := "TestTable"
	oldRes := map[string]interface{}{"Age": 30, "Name": "John"}
	expr := &models.UpdateExpressionCondition{}
	actionValue := "Name"
	updateAttr := models.UpdateAttr{PrimaryKeyMap: map[string]interface{}{}}
	mockStorage := new(MockStorage)

	mockStorage.On("TransactWriteSpannerRemove", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mockTxn).
		Return(&spanner.Mutation{}, nil)

	svc := &spannerService{st: mockStorage}
	result, _, _ := svc.TransactWriteRemove(ctx, tableName, updateAttr, actionValue, expr, oldRes, mockTxn)

	expected := map[string]interface{}{"Age": 30}
	if !reflect.DeepEqual(result, expected) {
		t.Errorf("Expected result %+v, got %+v", expected, result)
	}

	mockStorage.AssertExpectations(t)
}
func TestParsePartiQlToSpannerforSelect(t *testing.T) {

	// Set up the ExecuteStatement for the test case
	executeStatement := models.ExecuteStatement{
		Statement: "SELECT * FROM my_table WHERE column_name = ?",
		Parameters: []*dynamodb.AttributeValue{
			{
				S: aws.String("test_value"),
			},
		},
	}

	// Override the Translator with the mock
	// translatorObj := &translator.Translator{}
	// translatorObj = mockTranslator // replace with actual dependency injection if required

	// Call the function to test
	ctx := context.Background()
	stmt, err := parsePartiQlToSpannerforSelect(ctx, executeStatement)

	// Validate results
	if err != nil {
		t.Fatalf("Expected no error, but got: %v", err)
	}

	// Validate structure of stmt
	expectedSQL := "SELECT * FROM my_table WHERE column_name = @column_name;"
	if stmt.SQL != expectedSQL {
		t.Errorf("Expected SQL: %s, but got: %s", expectedSQL, stmt.SQL)
	}

	expectedParams := map[string]interface{}{
		"column_name": "test_value",
	}
	if len(stmt.Params) != len(expectedParams) {
		t.Errorf("Expected Params length: %d, but got: %d", len(expectedParams), len(stmt.Params))
	}

	for k, v := range expectedParams {
		if stmt.Params[k] != v {
			t.Errorf("Expected Params[%s]: %v, but got: %v", k, v, stmt.Params[k])
		}
	}
}

func TestConvertType(t *testing.T) {
	tests := []struct {
		columnName string
		val        interface{}
		columntype string
		expected   interface{}
		expectErr  bool
	}{
		{"name", "'Hello World'", "S", "Hello World", false},
		{"age", "25", "N", 25.0, false},
		{"weight", "70.5", "N", 70.5, false},
		{"score", "100.00", "N", 100.0, false},
		{"isActive", "true", "BOOL", true, false},
		{"isEnabled", "false", "BOOL", false, false},
		{"invalid", "abc", "N", nil, true},
		{"invalid", "xyz", "N", nil, true},
		{"unsupported", "test", "UNKNOWN_TYPE", nil, true},
	}

	for _, test := range tests {
		result, err := convertType(test.columnName, test.val, test.columntype)

		if test.expectErr && err == nil {
			t.Errorf("Expected an error for input %v, but got none", test)
		}
		if !test.expectErr && err != nil {
			t.Errorf("Did not expect an error for input %v, but got: %v", test, err)
		}
		if !test.expectErr && result != test.expected {
			t.Errorf("Expected result for input %v: %v, but got: %v", test, test.expected, result)
		}
	}
}

func setupDMLTestEnv(t *testing.T) {
	t.Helper()
	origConfig := models.DbConfigMap
	origDDL := models.TableDDL
	t.Cleanup(func() {
		models.DbConfigMap = origConfig
		models.TableDDL = origDDL
	})

	models.DbConfigMap = map[string]models.TableConfig{
		"employee":                        {ActualTable: "employee", PartitionKey: "emp_id"},
		"emp_alias":                       {ActualTable: "employee", PartitionKey: "emp_id"},
		"bad_alias_ddl":                   {ActualTable: "dynamodb_adapter_table_ddl"},
		"bad_alias_cfg":                   {ActualTable: "DYNAMODB_ADAPTER_CONFIG_MANAGER"},
		"bad_actual_name":                 {ActualTable: "emp-invalid"},
		"missing_ddl":                     {ActualTable: "missing_ddl"},
		"dynamodb_adapter_table_ddl":      {ActualTable: "dynamodb_adapter_table_ddl"},
		"dynamodb_adapter_config_manager": {ActualTable: "dynamodb_adapter_config_manager"},
	}
	models.TableDDL = map[string]map[string]string{
		"employee": {
			"emp_id":    "S",
			"d_id":      "S",
			"status":    "S",
			"address":   "S",
			"note":      "S",
			"name":      "S",
			"a":         "S",
			"b":         "S",
			"age":       "N",
			"is_active": "BOOL",
		},
		"dynamodb_adapter_table_ddl":      {"tableName": "S", "actualTable": "S"},
		"dynamodb_adapter_config_manager": {"tableName": "S", "config": "S"},
	}
}

func TestExecuteStatementDML_Valid(t *testing.T) {
	tests := []struct {
		name       string
		isUpdate   bool
		stmt       models.ExecuteStatement
		wantTable  string
		wantSQL    string
		wantParams map[string]interface{}
		forbidSQL  []string
	}{
		{
			name:     "UPDATE parameterized",
			isUpdate: true,
			stmt: models.ExecuteStatement{
				Statement:  "UPDATE employee SET status = ?, age = ?, is_active = ? WHERE emp_id = ?",
				AttrParams: []interface{}{"active", float64(33), true, "E1"},
			},
			wantTable: "employee",
			wantSQL:   "UPDATE `employee` SET `status` = @set_0 , `age` = @set_1 , `is_active` = @set_2 WHERE `emp_id` = @where_0;",
			wantParams: map[string]interface{}{
				"set_0":   "active",
				"set_1":   float64(33),
				"set_2":   true,
				"where_0": "E1",
			},
		},
		{
			name:     "UPDATE preserves literal single quotes in string parameter",
			isUpdate: true,
			stmt: models.ExecuteStatement{
				Statement:  "UPDATE employee SET note = ? WHERE emp_id = ?",
				AttrParams: []interface{}{"'quoted'", "E1"},
			},
			wantTable: "employee",
			wantSQL:   "UPDATE `employee` SET `note` = @set_0 WHERE `emp_id` = @where_0;",
			wantParams: map[string]interface{}{
				"set_0":   "'quoted'",
				"where_0": "E1",
			},
		},
		{
			name:     "UPDATE same column in SET and WHERE uses distinct keys",
			isUpdate: true,
			stmt: models.ExecuteStatement{
				Statement:  "UPDATE employee SET status = ? WHERE status = ?",
				AttrParams: []interface{}{"inactive", "active"},
			},
			wantTable: "employee",
			wantSQL:   "UPDATE `employee` SET `status` = @set_0 WHERE `status` = @where_0;",
			wantParams: map[string]interface{}{
				"set_0":   "inactive",
				"where_0": "active",
			},
		},
		{
			name:     "UPDATE inline literals with multi-word string, numeric, bool, and empty string",
			isUpdate: true,
			stmt: models.ExecuteStatement{
				Statement: "UPDATE employee SET address = 'New Shamli', note = '', age = -12.5, is_active = false WHERE is_active = true",
			},
			wantTable: "employee",
			wantSQL:   "UPDATE `employee` SET `address` = @set_0 , `note` = @set_1 , `age` = @set_2 , `is_active` = @set_3 WHERE `is_active` = @where_0;",
			wantParams: map[string]interface{}{
				"set_0":   "New Shamli",
				"set_1":   "",
				"set_2":   float64(-12.5),
				"set_3":   false,
				"where_0": true,
			},
		},
		{
			name:     "UPDATE mixed inline literal and parameter",
			isUpdate: true,
			stmt: models.ExecuteStatement{
				Statement:  "UPDATE employee SET status = 'active' WHERE emp_id = ?",
				AttrParams: []interface{}{"E2"},
			},
			wantTable: "employee",
			wantSQL:   "UPDATE `employee` SET `status` = @set_0 WHERE `emp_id` = @where_0;",
			wantParams: map[string]interface{}{
				"set_0":   "active",
				"where_0": "E2",
			},
		},
		{
			name:     "UPDATE quoted question mark is not counted as placeholder",
			isUpdate: true,
			stmt: models.ExecuteStatement{
				Statement:  "UPDATE employee SET note = '?' WHERE emp_id = ?",
				AttrParams: []interface{}{"E3"},
			},
			wantTable: "employee",
			wantSQL:   "UPDATE `employee` SET `note` = @set_0 WHERE `emp_id` = @where_0;",
			wantParams: map[string]interface{}{
				"set_0":   "?",
				"where_0": "E3",
			},
		},
		{
			name:     "UPDATE PartiQL doubled single quotes unescaped",
			isUpdate: true,
			stmt: models.ExecuteStatement{
				Statement: "UPDATE employee SET note = '''' WHERE name = 'O''Brien'",
			},
			wantTable: "employee",
			wantSQL:   "UPDATE `employee` SET `note` = @set_0 WHERE `name` = @where_0;",
			wantParams: map[string]interface{}{
				"set_0":   "'",
				"where_0": "O'Brien",
			},
		},
		{
			name:     "UPDATE alias rewritten to backtick-quoted actual table",
			isUpdate: true,
			stmt: models.ExecuteStatement{
				Statement: "UPDATE emp_alias SET status = 'ok' WHERE emp_id = 'E4'",
				TableName: "ignored_regex_table",
			},
			wantTable: "employee",
			wantSQL:   "UPDATE `employee` SET `status` = @set_0 WHERE `emp_id` = @where_0;",
			wantParams: map[string]interface{}{
				"set_0":   "ok",
				"where_0": "E4",
			},
		},
		{
			name:     "DELETE repeated WHERE column binds distinct values",
			isUpdate: false,
			stmt: models.ExecuteStatement{
				Statement: "DELETE FROM employee WHERE age >= 10 AND age <= 20",
			},
			wantTable: "employee",
			wantSQL:   "DELETE FROM `employee` WHERE `age` >= @where_0 AND `age` <= @where_1;",
			wantParams: map[string]interface{}{
				"where_0": float64(10),
				"where_1": float64(20),
			},
		},
		{
			name:     "DELETE parameterized",
			isUpdate: false,
			stmt: models.ExecuteStatement{
				Statement:  "DELETE FROM employee WHERE emp_id = ?",
				AttrParams: []interface{}{"E5"},
			},
			wantTable: "employee",
			wantSQL:   "DELETE FROM `employee` WHERE `emp_id` = @where_0;",
			wantParams: map[string]interface{}{
				"where_0": "E5",
			},
		},
		{
			name:     "DELETE mixed inline literal and parameter",
			isUpdate: false,
			stmt: models.ExecuteStatement{
				Statement:  "DELETE FROM employee WHERE status = 'inactive' AND emp_id = ?",
				AttrParams: []interface{}{"E6"},
			},
			wantTable: "employee",
			wantSQL:   "DELETE FROM `employee` WHERE `status` = @where_0 AND `emp_id` = @where_1;",
			wantParams: map[string]interface{}{
				"where_0": "inactive",
				"where_1": "E6",
			},
		},
		{
			name:     "DELETE trailing backslash literal stays strictly bound in Params",
			isUpdate: false,
			stmt: models.ExecuteStatement{
				Statement: `DELETE FROM employee WHERE a = 'x\' AND b = 'c'`,
			},
			wantTable: "employee",
			wantSQL:   "DELETE FROM `employee` WHERE `a` = @where_0 AND `b` = @where_1;",
			wantParams: map[string]interface{}{
				"where_0": `x\`,
				"where_1": "c",
			},
			forbidSQL: []string{`x\`, `'c'`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupDMLTestEnv(t)
			tr := &translator.Translator{}
			var (
				parsed *translator.DeleteUpdateQueryMap
				err    error
			)
			if tt.isUpdate {
				parsed, err = tr.ToSpannerUpdate(tt.stmt.Statement)
			} else {
				parsed, err = tr.ToSpannerDelete(tt.stmt.Statement)
			}
			if err != nil {
				t.Fatalf("unexpected translate error: %v", err)
			}
			if err := prepareAndBindDML(parsed, tt.stmt.AttrParams, tt.isUpdate); err != nil {
				t.Fatalf("unexpected prepare error: %v", err)
			}
			if parsed.Table != tt.wantTable {
				t.Errorf("Table = %q, want %q", parsed.Table, tt.wantTable)
			}
			if parsed.SpannerQuery != tt.wantSQL {
				t.Errorf("SpannerQuery = %q, want %q", parsed.SpannerQuery, tt.wantSQL)
			}
			if !reflect.DeepEqual(parsed.Params, tt.wantParams) {
				t.Errorf("Params = %#v, want %#v", parsed.Params, tt.wantParams)
			}
			for _, bad := range tt.forbidSQL {
				if strings.Contains(parsed.SpannerQuery, bad) {
					t.Errorf("SpannerQuery %q unexpectedly contained literal %q", parsed.SpannerQuery, bad)
				}
			}
		})
	}
}

func TestExecuteStatementDML_Rejected(t *testing.T) {
	tests := []struct {
		name     string
		isUpdate bool
		stmt     models.ExecuteStatement
		wantSub  string
	}{
		{
			name:     "Unmapped table rejected on DELETE without Parameters",
			isUpdate: false,
			stmt:     models.ExecuteStatement{Statement: "DELETE FROM secret WHERE id = '1'"},
			wantSub:  "ResourceNotFoundException",
		},
		{
			name:     "Unmapped table rejected on UPDATE without Parameters",
			isUpdate: true,
			stmt:     models.ExecuteStatement{Statement: "UPDATE secret SET x = '1' WHERE id = '1'"},
			wantSub:  "ResourceNotFoundException",
		},
		{
			name:     "System table ddl rejected",
			isUpdate: false,
			stmt:     models.ExecuteStatement{Statement: "DELETE FROM dynamodb_adapter_table_ddl WHERE tableName = 'employee'"},
			wantSub:  "ValidationException",
		},
		{
			name:     "System table config_manager rejected",
			isUpdate: true,
			stmt:     models.ExecuteStatement{Statement: "UPDATE dynamodb_adapter_config_manager SET config = 'x' WHERE tableName = 'employee'"},
			wantSub:  "ValidationException",
		},
		{
			name:     "System table ddl mixed case rejected",
			isUpdate: false,
			stmt:     models.ExecuteStatement{Statement: "DELETE FROM DynamoDB_Adapter_Table_DDL WHERE tableName = 'employee'"},
			wantSub:  "ValidationException",
		},
		{
			name:     "System table config_manager mixed case rejected",
			isUpdate: false,
			stmt:     models.ExecuteStatement{Statement: "DELETE FROM DYNAMODB_ADAPTER_CONFIG_MANAGER WHERE tableName = 'employee'"},
			wantSub:  "ValidationException",
		},
		{
			name:     "Alias pointing to system table ddl rejected",
			isUpdate: true,
			stmt:     models.ExecuteStatement{Statement: "UPDATE bad_alias_ddl SET actualTable = 'x' WHERE tableName = 'employee'"},
			wantSub:  "ValidationException",
		},
		{
			name:     "Alias pointing to system table config_manager rejected",
			isUpdate: false,
			stmt:     models.ExecuteStatement{Statement: "DELETE FROM bad_alias_cfg WHERE tableName = 'employee'"},
			wantSub:  "ValidationException",
		},
		{
			name:     "Regex spoof blocked because parsed table is secret",
			isUpdate: true,
			stmt: models.ExecuteStatement{
				Statement: "UPDATE secret SET x = 'FROM employee' WHERE id = '1'",
				TableName: "employee",
			},
			wantSub: "ResourceNotFoundException",
		},
		{
			name:     "Invalid ActualTable identifier rejected",
			isUpdate: false,
			stmt:     models.ExecuteStatement{Statement: "DELETE FROM bad_actual_name WHERE emp_id = '1'"},
			wantSub:  "ValidationException",
		},
		{
			name:     "Table missing from TableDDL rejected",
			isUpdate: false,
			stmt:     models.ExecuteStatement{Statement: "DELETE FROM missing_ddl WHERE emp_id = '1'"},
			wantSub:  "ResourceNotFoundException: missing_ddl",
		},
		{
			name:     "Bare identifier tautology rejected for string column",
			isUpdate: false,
			stmt:     models.ExecuteStatement{Statement: "DELETE FROM employee WHERE d_id = d_id"},
			wantSub:  "ValidationException",
		},
		{
			name:     "Bare identifier tautology rejected for numeric column",
			isUpdate: false,
			stmt:     models.ExecuteStatement{Statement: "DELETE FROM employee WHERE age = age"},
			wantSub:  "error converting to float64",
		},
		{
			name:     "Unknown column rejected",
			isUpdate: true,
			stmt:     models.ExecuteStatement{Statement: "UPDATE employee SET nope = '1' WHERE emp_id = '1'"},
			wantSub:  "ValidationException",
		},
		{
			name:     "Backtick in column rejected",
			isUpdate: true,
			stmt:     models.ExecuteStatement{Statement: "UPDATE employee SET \"a`b\" = '1' WHERE emp_id = '1'"},
			wantSub:  "ValidationException",
		},
		{
			name:     "IN operator rejected on UPDATE",
			isUpdate: true,
			stmt:     models.ExecuteStatement{Statement: "UPDATE employee SET status = 'active' WHERE emp_id IN ('E001', 'E002')"},
			wantSub:  "ValidationException",
		},
		{
			name:     "IN operator rejected on DELETE",
			isUpdate: false,
			stmt:     models.ExecuteStatement{Statement: "DELETE FROM employee WHERE emp_id IN ('E001', 'E002')"},
			wantSub:  "ValidationException",
		},
		{
			name:     "Malformed syntax rejected",
			isUpdate: true,
			stmt:     models.ExecuteStatement{Statement: "UPDATE employee SET"},
			wantSub:  "ValidationException",
		},
		{
			name:     "Too few parameters rejected on UPDATE",
			isUpdate: true,
			stmt: models.ExecuteStatement{
				Statement:  "UPDATE employee SET status = ? WHERE emp_id = ?",
				AttrParams: []interface{}{"active"},
			},
			wantSub: "ValidationException",
		},
		{
			name:     "Too many parameters rejected on UPDATE",
			isUpdate: true,
			stmt: models.ExecuteStatement{
				Statement:  "UPDATE employee SET status = ? WHERE emp_id = 'E1'",
				AttrParams: []interface{}{"active", "extra"},
			},
			wantSub: "ValidationException",
		},
		{
			name:     "Extra parameters rejected on inline DELETE",
			isUpdate: false,
			stmt: models.ExecuteStatement{
				Statement:  "DELETE FROM employee WHERE emp_id = 'E1'",
				AttrParams: []interface{}{"extra"},
			},
			wantSub: "ValidationException",
		},
		{
			name:     "Missing parameter rejected on DELETE",
			isUpdate: false,
			stmt: models.ExecuteStatement{
				Statement: "DELETE FROM employee WHERE emp_id = ?",
			},
			wantSub: "ValidationException",
		},
		{
			name:     "Non-string parameter rejected for S column",
			isUpdate: true,
			stmt: models.ExecuteStatement{
				Statement:  "UPDATE employee SET status = ? WHERE emp_id = 'E1'",
				AttrParams: []interface{}{float64(123)},
			},
			wantSub: "ValidationException",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupDMLTestEnv(t)
			var err error
			if tt.isUpdate {
				_, err = ExecuteStatementForUpdate(context.Background(), tt.stmt)
			} else {
				_, err = ExecuteStatementForDelete(context.Background(), tt.stmt)
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.wantSub)
			}
			if !strings.Contains(err.Error(), tt.wantSub) {
				t.Errorf("error = %q, want substring %q", err.Error(), tt.wantSub)
			}
		})
	}
}

func TestPrepareAndBindDML_EdgeCases(t *testing.T) {
	setupDMLTestEnv(t)

	t.Run("Allocates fresh Params map without mutating prior map", func(t *testing.T) {
		oldParams := map[string]interface{}{"stale": "value"}
		parsed := &translator.DeleteUpdateQueryMap{
			Table:   "employee",
			Clauses: []translator.Clause{{Column: "emp_id", Operator: "=", Value: "'E1'"}},
			Params:  oldParams,
		}
		if err := prepareAndBindDML(parsed, nil, false); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, exists := parsed.Params["stale"]; exists {
			t.Errorf("expected fresh Params map without stale key, got %#v", parsed.Params)
		}
		if oldParams["stale"] != "value" || len(oldParams) != 1 {
			t.Errorf("old Params map was mutated: %#v", oldParams)
		}
	})

	t.Run("Rejects invalid string literals, backtick column, and disallowed operators", func(t *testing.T) {
		cases := []*translator.DeleteUpdateQueryMap{
			{Table: "employee", Clauses: []translator.Clause{{Column: "emp_id", Operator: "=", Value: "'"}}},
			{Table: "employee", Clauses: []translator.Clause{{Column: "emp_id", Operator: "=", Value: "'''"}}},
			{Table: "employee", Clauses: []translator.Clause{{Column: "emp_id", Operator: "=", Value: "bare"}}},
			{Table: "employee", Clauses: []translator.Clause{{Column: "emp`id", Operator: "=", Value: "'1'"}}},
			{Table: "employee", Clauses: []translator.Clause{{Column: "emp_id", Operator: "IN", Value: "'1'"}}},
			{Table: "employee", Clauses: []translator.Clause{{Column: "emp_id", Operator: "LIKE", Value: "'E%'"}}},
		}
		for _, tc := range cases {
			if err := prepareAndBindDML(tc, nil, false); err == nil || err.Error() != "ValidationException" {
				t.Errorf("expected ValidationException for %+v, got %v", tc, err)
			}
		}
	})
}

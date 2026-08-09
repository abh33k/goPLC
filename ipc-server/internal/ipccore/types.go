package ipccore

import (
	"context"
	"strings"
)

type Request struct {
	Context context.Context
	Operator string
	User     string
	Password string
	OBD      string
	BCID     string
	WKST     string
	MAT      string
	LOT      string
	QTY      string
	Flag     int
	LabelCode string
	BC2D     string
}

type Result struct {
	Success    bool
	Message    string
	HTTPStatus int
	Data       map[string]interface{}
}

func NormalizeOperator(raw string) string {
	return strings.ToUpper(strings.TrimSuffix(raw, "@its.jnj.com"))
}

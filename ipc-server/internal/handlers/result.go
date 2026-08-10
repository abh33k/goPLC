package handlers

import (
	"fmt"
	"net/http"

	"github.com/abheek/goPLC/ipc-server/internal/ipccore"
)

var core = ipccore.Default()

func writeResult(w http.ResponseWriter, res ipccore.Result) {
	m := map[string]interface{}{
		"success": res.Success,
		"message": res.Message,
	}
	for k, v := range res.Data {
		m[k] = v
	}
	status := res.HTTPStatus
	if status == 0 {
		status = http.StatusOK
	}
	writeJSON(w, status, m)
}

func asString(payload map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if v, ok := payload[k]; ok {
			s := fmt.Sprint(v)
			if s != "" && s != "<nil>" {
				return s
			}
		}
	}
	return ""
}

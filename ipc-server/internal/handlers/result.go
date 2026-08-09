package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/abheek/goPLC/ipc-server/internal/ipccore"
)

var core = ipccore.New()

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

func buildResult(res ipccore.Result) (bool, string) {
	m := map[string]interface{}{
		"success": res.Success,
		"message": res.Message,
	}
	for k, v := range res.Data {
		m[k] = v
	}
	b, _ := json.Marshal(m)
	return res.Success, string(b)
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

func argString(args map[string]interface{}, key string) string {
	if args == nil {
		return ""
	}
	v, _ := args[key].(string)
	return v
}

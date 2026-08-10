//go:build legacy_ipc_opcua_server

package handlers

import (
	"encoding/json"

	"github.com/abheek/goPLC/ipc-server/internal/ipccore"
)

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

func argString(args map[string]interface{}, key string) string {
	if args == nil {
		return ""
	}
	v, _ := args[key].(string)
	return v
}

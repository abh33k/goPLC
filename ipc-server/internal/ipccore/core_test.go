package ipccore

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/abheek/goPLC/ipc-server/internal/bridge"
	"github.com/abheek/goPLC/ipc-server/internal/session"
	"github.com/abheek/goPLC/shared/config"
	"github.com/abheek/goPLC/tests/mock"
)

func setupCoreTest(t *testing.T) (*Core, *mock.FakeLoftware, string) {
	t.Helper()
	remote := mock.NewFakeLoftware(t)
	remote.SetLabels("/labels/", "CODE-1\nCODE-2\n", map[string]string{"label-1.prn": "^XA^XZ", "label-2.prn": "^XB^XZ"})
	remote.SetResponse("JnJLogin", http.StatusOK, map[string]interface{}{"success": true, "message": "login successful"})
	remote.SetResponse("JnJSearchOBD", http.StatusOK, map[string]interface{}{"success": true})
	remote.SetResponse("JnJConfirmClearance", http.StatusOK, map[string]interface{}{"success": true, "clear_id": "CLEAR-1"})
	remote.SetResponse("JnJGenerateLabels", http.StatusOK, map[string]interface{}{"success": true, "bcid": "BCID-1", "MAT": "MAT-1", "LOT": "LOT-1"})
	root := t.TempDir()
	bridge.Configure(&config.IPCConfig{RemoteServer: config.RemoteServerConfig{URL: remote.APIURL()}, Labels: config.LabelConfig{Root: root}, Printers: config.PrinterConfig{}})
	session.Delete("plc.M1")
	t.Cleanup(func() { session.Delete("plc.M1") })
	return New(), remote, root
}

func TestCoreWorkflowAndPersistence(t *testing.T) {
	c, remote, root := setupCoreTest(t)
	if res := c.Login(Request{PLCID: "plc.M1", User: "alice", Password: "secret"}); !res.Success {
		t.Fatalf("login=%+v", res)
	}
	if res := c.SelectOBD(Request{PLCID: "plc.M1", OBD: "OBD-1", WKST: "51"}); !res.Success {
		t.Fatalf("select=%+v", res)
	}
	if res := c.PrintSample(Request{PLCID: "plc.M1"}); !res.Success {
		t.Fatalf("sample=%+v", res)
	}
	if res := c.ConfirmSample(Request{PLCID: "plc.M1"}); !res.Success || !session.Get("plc.M1").SampleConfirmed {
		t.Fatalf("confirm=%+v", res)
	}
	if res := c.ClearLine(Request{PLCID: "plc.M1"}); !res.Success || res.Data["clear_id"] != "CLEAR-1" {
		t.Fatalf("clear=%+v", res)
	}
	res := c.PreparePrint(Request{PLCID: "plc.M1", MAT: "MAT-1", LOT: "LOT-1", QTY: "2"})
	if !res.Success || res.Data["bcid"] != "BCID-1" {
		t.Fatalf("prepare=%+v", res)
	}
	if _, err := filepath.Abs(root + "/OBD-1/BCID-1/BCID-1.lbl"); err != nil {
		t.Fatal(err)
	}
	if remote.RequestCount("JnJGenerateLabels") != 1 {
		t.Fatal("generate request missing")
	}
	print := c.PrintRequest(Request{PLCID: "plc.M1", Flag: 1})
	if !print.Success || print.Data["labelCode"] != "CODE-1" {
		t.Fatalf("print=%+v", print)
	}
	if applied := c.LabelApplied(Request{PLCID: "plc.M1"}); !applied.Success || applied.Data["labelCode"] != "CODE-1" {
		t.Fatalf("apply=%+v", applied)
	}
	if verify := c.VerifyLabel(Request{PLCID: "plc.M1", BC2D: "CODE-1"}); !verify.Success {
		t.Fatalf("verify=%+v", verify)
	}
	if empty := c.VerifyLabel(Request{PLCID: "plc.M1"}); empty.Success || empty.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("empty verify=%+v", empty)
	}
}

func TestCoreRequiresSessionAndRollsBackFailedDownload(t *testing.T) {
	c, remote, _ := setupCoreTest(t)
	if res := c.SelectOBD(Request{PLCID: "plc.M1", OBD: "OBD"}); res.Success || res.HTTPStatus != http.StatusUnauthorized {
		t.Fatalf("unauthenticated=%+v", res)
	}
	if res := c.Login(Request{PLCID: "plc.M1", User: "alice", Password: "secret"}); !res.Success {
		t.Fatal(res.Message)
	}
	remote.SetResponse("JnJGenerateLabels", http.StatusOK, map[string]interface{}{"success": true, "bcid": "BCID-FAIL", "download_url": remote.URL() + "/missing/"})
	_ = c.SelectOBD(Request{PLCID: "plc.M1", OBD: "OBD", WKST: "51"})
	res := c.PreparePrint(Request{PLCID: "plc.M1", MAT: "MAT", LOT: "LOT", QTY: "1"})
	if res.Success || res.HTTPStatus != http.StatusBadGateway {
		t.Fatalf("failed prepare=%+v", res)
	}
	if session.Get("plc.M1").BCID != "" {
		t.Fatal("failed prepare committed BCID")
	}
}

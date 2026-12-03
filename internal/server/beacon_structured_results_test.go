package server

import (
	"strings"
	"testing"
	"time"

	"github.com/r0si/sovereign/internal/crypto"
	"github.com/r0si/sovereign/internal/db"
)

func seedStructuredBeaconTask(t *testing.T, s *Server, agentID string, tenantID uint, taskType, command, status string) (db.Implant, db.Task) {
	t.Helper()
	agent := db.Implant{ID: agentID, TenantID: tenantID, Hostname: "STRUCTURED-" + agentID}
	if err := s.db.Create(&agent).Error; err != nil {
		t.Fatalf("seed agent: %v", err)
	}
	task := db.Task{AgentID: agentID, TenantID: tenantID, Type: taskType, Command: command, Status: status}
	if err := s.db.Create(&task).Error; err != nil {
		t.Fatalf("seed task: %v", err)
	}
	return agent, task
}

func TestBeaconStructuredIngestRejectsWrongAgentTypeAndTerminalTask(t *testing.T) {
	crypto.InitLootEncryption(tenantVisibilityMasterHex)
	for _, tc := range []struct {
		name       string
		wrongAgent bool
		wrongType  bool
		terminal   bool
	}{
		{name: "wrong agent", wrongAgent: true},
		{name: "wrong result type", wrongType: true},
		{name: "terminal task", terminal: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, database := newBeaconFinalityTestServer(t)
			status := "running"
			if tc.terminal {
				status = "completed"
			}
			agent, task := seedStructuredBeaconTask(t, s, "guard-agent", 1, "browser_steal", "", status)
			caller := agent
			if tc.wrongAgent {
				caller = db.Implant{ID: "guard-other", TenantID: 1}
			}
			resultType := "browser_steal"
			if tc.wrongType {
				resultType = "shell"
			}
			_ = s.processTaskResults(caller, []taskResult{{
				TaskID: task.ID, Type: resultType, ResultID: "guard-1",
				Output: `{"credentials":["browser|https://example.invalid|alice|secret|"]}`,
			}}, caller.ID, time.Now())
			var credentials int64
			if err := database.Model(&db.CredentialEntry{}).Count(&credentials).Error; err != nil {
				t.Fatal(err)
			}
			if credentials != 0 {
				t.Fatalf("unauthenticated structured side effect landed: credentials=%d", credentials)
			}
			if tc.wrongAgent || tc.terminal {
				var stored db.Task
				if err := database.First(&stored, task.ID).Error; err != nil {
					t.Fatal(err)
				}
				if stored.Status != status {
					t.Fatalf("guarded task status=%q, want %q", stored.Status, status)
				}
			}
		})
	}
}

func TestBeaconLateralResultRecordsCanonicalHostOnlyOnSuccess(t *testing.T) {
	crypto.InitLootEncryption(tenantVisibilityMasterHex)
	for _, tc := range []struct {
		name    string
		command string
		err     string
		want    bool
	}{
		{name: "success", command: "wmi|10.0.0.20|alice|secret|whoami", want: true},
		{name: "failed", command: "winrm|10.0.0.21|alice|secret|whoami", err: "access denied"},
		{name: "non canonical", command: `{"method":"wmi","target":"10.0.0.22"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, database := newBeaconFinalityTestServer(t)
			agent, task := seedStructuredBeaconTask(t, s, "lateral-result", 1, "lateral", tc.command, "running")
			_ = s.processTaskResults(agent, []taskResult{{
				TaskID: task.ID, Type: "lateral", ResultID: "lateral-result-1", Output: "lateral output", Error: tc.err,
			}}, agent.ID, time.Now())
			var hosts []db.NetworkHost
			if err := database.Find(&hosts).Error; err != nil {
				t.Fatal(err)
			}
			if tc.want {
				if len(hosts) != 1 || hosts[0].IP != "10.0.0.20" || !strings.Contains(hosts[0].Services, `"method":"wmi"`) {
					t.Fatalf("lateral host=%+v, want canonical wmi target", hosts)
				}
			} else if len(hosts) != 0 {
				t.Fatalf("failed/non-canonical lateral result created hosts: %+v", hosts)
			}
		})
	}
}

func TestBeaconBrowserAndWifiTextFormatsPopulateVault(t *testing.T) {
	crypto.InitLootEncryption(tenantVisibilityMasterHex)
	s, database := newBeaconFinalityTestServer(t)

	browserAgent, browserTask := seedStructuredBeaconTask(t, s, "browser-text", 1, "browser_steal", "all", "running")
	_ = s.processTaskResults(browserAgent, []taskResult{{
		TaskID: browserTask.ID, Type: "browser_steal", ResultID: "browser-text-1",
		Output: "=== Chrome Passwords ===\nURL: https://example.test\nUser: alice\nPass: browser:secret\n---\n",
	}}, browserAgent.ID, time.Now())

	wifiAgent, wifiTask := seedStructuredBeaconTask(t, s, "wifi-text", 1, "wifi_creds", "wifi_creds:all", "running")
	_ = s.processTaskResults(wifiAgent, []taskResult{{
		TaskID: wifiTask.ID, Type: "wifi_creds", ResultID: "wifi-text-1",
		Output: "=== WiFi Credentials ===\n--- Profile: CorpNet ---\nKey Content : wifi:secret\n",
	}}, wifiAgent.ID, time.Now())

	var browser db.CredentialEntry
	if err := database.Where("source = ?", "browser").First(&browser).Error; err != nil {
		t.Fatal(err)
	}
	if note := decryptCredNotes(browser.Notes); !strings.Contains(note, "browser|https://example.test|alice|browser:secret|") {
		t.Fatalf("browser note=%q", note)
	}
	var wifi db.CredentialEntry
	if err := database.Where("source = ?", "wifi").First(&wifi).Error; err != nil {
		t.Fatal(err)
	}
	if wifi.Username != "CorpNet" || wifi.Password != "wifi:secret" || wifi.TenantID != 1 {
		t.Fatalf("wifi credential=%+v", wifi)
	}
}

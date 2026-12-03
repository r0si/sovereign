package server

import (
	"os"
	"sort"
	"strings"
	"testing"
)

// TestAutomationEventCatalogueMatchesEverything ties three surfaces to one list.
//
// The catalogue exists so a console can build its event dropdown without hardcoding strings; docs/AUTOMATION_RULES.md tells an operator
// what the fields mean. Two consumers, one registry - so the test checks the catalogue against the registry constants AND against the
// documentation, and the endpoint against the catalogue. Without that, one of the three drifts and the console offers an event no rule
// can receive, or the page documents one that no longer fires.
func TestAutomationEventCatalogueMatchesRegistryAndDocs(t *testing.T) {
	// The catalogue is consumed by the AI tool that creates automation rules
	// (it validates event_type against it); the HTTP endpoint that published it
	// was removed with the unrouted automation surface. Two consumers remain -
	// the registry constants and docs/AUTOMATION_RULES.md - so keep all three in
	// agreement: a console (or the model) must not offer an event no rule can
	// receive, nor a field an event no longer carries.
	served := make([]string, 0, len(automationEventCatalogue))
	fieldsByEvent := map[string][]string{}
	for _, event := range automationEventCatalogue {
		if event.Event == "" || event.Answers == "" {
			t.Fatalf("an event row is incomplete: %+v", event)
		}
		served = append(served, string(event.Event))
		if event.Fields == nil {
			event.Fields = []string{}
		}
		fieldsByEvent[string(event.Event)] = event.Fields
	}
	sort.Strings(served)

	registry := []string{
		string(EventImplantCheckin), string(EventImplantDisconnect), string(EventTaskComplete),
		string(EventTaskFail), string(EventCredentialFound), string(EventAlertTriggered),
		string(EventBuildFailed), string(EventBuildSucceeded), string(EventShellOutput),
	}
	sort.Strings(registry)
	if strings.Join(served, ",") != strings.Join(registry, ",") {
		t.Fatalf("catalogue = %v, registry = %v", served, registry)
	}

	raw, err := os.ReadFile("../../docs/AUTOMATION_RULES.md")
	if err != nil {
		t.Fatalf("the automation docs are missing: %v", err)
	}
	for _, eventType := range served {
		if !strings.Contains(string(raw), "`"+eventType+"`") {
			t.Fatalf("docs/AUTOMATION_RULES.md does not list %q", eventType)
		}
	}
	for eventType, fields := range fieldsByEvent {
		for _, field := range fields {
			if !strings.Contains(string(raw), "`"+field+"`") && !strings.Contains(string(raw), field) {
				t.Fatalf("%s publishes the field %q, which the page does not mention", eventType, field)
			}
		}
	}
	if len(fieldsByEvent[string(EventBuildFailed)]) != 6 {
		t.Fatalf("build.failed fields = %v, want the six the event carries", fieldsByEvent[string(EventBuildFailed)])
	}
}

package crmlist

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakePortal struct {
	calls    []string
	params   []map[string]any
	elements map[string]int64
	nextID   int64
}

func (p *fakePortal) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		method := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/hook/"), ".json")
		var params map[string]any
		if err := json.NewDecoder(r.Body).Decode(&params); err != nil {
			t.Fatal(err)
		}
		p.calls = append(p.calls, method)
		p.params = append(p.params, params)
		if params["IBLOCK_TYPE_ID"] != "lists" || params["IBLOCK_ID"] != float64(32) {
			t.Errorf("%s: wrong list %v/%v", method, params["IBLOCK_TYPE_ID"], params["IBLOCK_ID"])
		}
		var result any
		switch method {
		case "lists.element.get":
			found := []map[string]any{}
			if id, ok := p.elements[params["ELEMENT_CODE"].(string)]; ok {
				found = append(found, map[string]any{"ID": id})
			}
			result = found
		case "lists.element.add":
			p.nextID++
			p.elements[params["ELEMENT_CODE"].(string)] = p.nextID
			result = p.nextID
		case "lists.element.update":
			result = true
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "ERROR_METHOD_NOT_FOUND"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": result})
	}
}

func TestSaveAddsThenUpdates(t *testing.T) {
	portal := &fakePortal{elements: map[string]int64{}, nextID: 40}
	server := httptest.NewServer(portal.handler(t))
	defer server.Close()
	list := &List{WebhookURL: server.URL + "/hook", TypeID: "lists", ID: 32, HTMLProperty: "PROPERTY_98", SubjectProperty: "PROPERTY_99"}
	element := Element{Code: "reviewdesk-e1", Name: "Board · Stage · EN", HTML: `<a href="https://x.test/?a=1&b=2">Hi 'you'</a>`, Subject: "Hello"}

	id, err := list.Save(context.Background(), 0, element)
	if err != nil || id != 41 {
		t.Fatalf("expected new element 41, got %d (%v)", id, err)
	}
	if got := strings.Join(portal.calls, ","); got != "lists.element.get,lists.element.add" {
		t.Fatalf("calls: %s", got)
	}
	fields := portal.params[1]["FIELDS"].(map[string]any)
	html := fields["PROPERTY_98"].(map[string]any)
	if html["TYPE"] != "HTML" || html["TEXT"] != `&lt;a href=&quot;https://x.test/?a=1&amp;b=2&quot;&gt;Hi 'you'&lt;/a&gt;` {
		t.Fatalf("expected escaped HTML, got %v", html)
	}
	if fields["PROPERTY_99"] != "Hello" || fields["NAME"] != "Board · Stage · EN" {
		t.Fatalf("fields: %v", fields)
	}

	// With the ID kept, the element is updated in place.
	portal.calls = nil
	if id, err := list.Save(context.Background(), 41, element); err != nil || id != 41 {
		t.Fatalf("expected update of 41, got %d (%v)", id, err)
	}
	if got := strings.Join(portal.calls, ","); got != "lists.element.update" {
		t.Fatalf("calls: %s", got)
	}

	// A lost ID is found again by the element's code.
	portal.calls = nil
	if id, err := list.Save(context.Background(), 0, element); err != nil || id != 41 {
		t.Fatalf("expected the element found by code, got %d (%v)", id, err)
	}
	if got := strings.Join(portal.calls, ","); got != "lists.element.get,lists.element.update" {
		t.Fatalf("calls: %s", got)
	}
}

func TestSaveReportsPortalErrorsWithoutWebhook(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "ACCESS_DENIED", "error_description": "no rights"})
	}))
	defer server.Close()
	list := &List{WebhookURL: server.URL + "/secret-token", TypeID: "lists", ID: 32, HTMLProperty: "PROPERTY_98"}
	_, err := list.Save(context.Background(), 5, Element{Code: "c", Name: "n", HTML: "<p>x</p>"})
	if err == nil || !strings.Contains(err.Error(), "ACCESS_DENIED") || strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("expected the portal error without the webhook, got %v", err)
	}
}

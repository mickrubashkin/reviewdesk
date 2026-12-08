package emails

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/mickrubashkin/reviewdesk/apps/api/internal/core/crmlist"
)

type fakeCRMList struct {
	saved []crmlist.Element
	ids   []int64
	fail  bool
}

func (l *fakeCRMList) Save(_ context.Context, id int64, element crmlist.Element) (int64, error) {
	if l.fail {
		return 0, errors.New("lists.element.update: ACCESS_DENIED")
	}
	l.saved = append(l.saved, element)
	l.ids = append(l.ids, id)
	if id == 0 {
		id = 77
	}
	return id, nil
}

func useFakeCRMList(t *testing.T, list *fakeCRMList) {
	previous := openCRMList
	openCRMList = func() (crmListSaver, bool) {
		if list == nil {
			return nil, false
		}
		return list, true
	}
	t.Cleanup(func() { openCRMList = previous })
}

func TestUploadToCRMListMarksLinkedRobots(t *testing.T) {
	dbpool := testDBPool(t)
	ctx := context.Background()
	superAdmin := createTestUserWithRole(t, dbpool, "super_admin")
	board := createTestBoard(t, dbpool, "email-crm-list-test", []string{"registered"})
	if _, err := dbpool.Exec(ctx, `
		INSERT INTO board_regions (board_key, key, name, language, managers) VALUES ($1, 'br', 'BR', 'br', '{Pedro,Diego}');
	`, board); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = dbpool.Exec(context.Background(), `DELETE FROM email_events WHERE email_id IN (SELECT id FROM emails WHERE sequence = $1);`, board)
		_, _ = dbpool.Exec(context.Background(), `DELETE FROM emails WHERE sequence = $1;`, board)
		_, _ = dbpool.Exec(context.Background(), `DELETE FROM board_regions WHERE board_key = $1;`, board)
	})
	var emailID string
	if err := dbpool.QueryRow(ctx, `
		INSERT INTO emails (slug, title, sequence, stage, sort_order, language, variant, original_html, template_html, region_key, review_status, subject)
		VALUES ('email-crm-list-test', 'Welcome', $1, 'registered', 101, 'br', 'new', '<p>x</p>', '<p>Hi "there"</p>', 'br', 'draft', 'Bem-vindo')
		RETURNING id;
	`, board).Scan(&emailID); err != nil {
		t.Fatal(err)
	}
	insertTestEmailVersion(t, dbpool, emailID, superAdmin.Email, "manual")

	list := &fakeCRMList{}
	useFakeCRMList(t, list)
	router := chi.NewRouter()
	RegisterEmailRoutes(router, dbpool)
	send := func(method, path, body string) (int, crmListResponse) {
		request := httptest.NewRequest(method, "/api/emails/"+emailID+path, bytes.NewReader([]byte(body)))
		request = withAuthUser(request, superAdmin)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		var decoded crmListResponse
		if response.Code == http.StatusOK {
			if err := json.Unmarshal(response.Body.Bytes(), &decoded); err != nil {
				t.Fatal(err)
			}
		}
		return response.Code, decoded
	}
	robotState := func(response crmListResponse) string {
		parts := []string{}
		for _, robot := range response.UploadRobots {
			state := robot.Robot + ":"
			if robot.Version != nil {
				state += string(rune('0' + *robot.Version))
			} else {
				state += "-"
			}
			if robot.FromList {
				state += "L"
			}
			parts = append(parts, state)
		}
		return strings.Join(parts, " ")
	}

	if code, _ := send(http.MethodPost, "/crm-list", `{"version":1}`); code != http.StatusConflict {
		t.Fatalf("expected 409 for a draft, got %d", code)
	}
	if _, err := dbpool.Exec(ctx, `UPDATE emails SET review_status = 'ready' WHERE id = $1;`, emailID); err != nil {
		t.Fatal(err)
	}
	if code, _ := send(http.MethodPatch, "/list-robots", `{"robots":["Pedro"],"from_list":true}`); code != http.StatusConflict {
		t.Fatalf("expected 409 for linking before the first upload, got %d", code)
	}
	if code, _ := send(http.MethodPost, "/crm-list", `{"version":2}`); code != http.StatusConflict {
		t.Fatalf("expected 409 for a version the email does not have, got %d", code)
	}

	code, response := send(http.MethodPost, "/crm-list", `{"version":1}`)
	if code != http.StatusOK {
		t.Fatalf("expected 200, got %d", code)
	}
	if response.CRMList.ElementID == nil || *response.CRMList.ElementID != 77 || response.CRMList.Version == nil || *response.CRMList.Version != 1 {
		t.Fatalf("expected element 77 with version 1, got %+v", response.CRMList)
	}
	saved := list.saved[0]
	if saved.Code != "reviewdesk-"+emailID || saved.Subject != "Bem-vindo" || !strings.Contains(saved.HTML, "<p>Hi &#34;there&#34;</p>") {
		t.Fatalf("unexpected element %+v", saved)
	}
	if saved.Name != "email-crm-list-test · registered · Welcome · BR · BR" {
		t.Fatalf("unexpected element name %q", saved.Name)
	}
	if got := robotState(response); got != "Pedro:- Diego:-" {
		t.Fatalf("no robot reads from the list yet: %s", got)
	}

	code, response = send(http.MethodPatch, "/list-robots", `{"robots":["Diego"],"from_list":true}`)
	if got := robotState(response); code != http.StatusOK || got != "Pedro:- Diego:1L" {
		t.Fatalf("expected Diego on the list's version, got %d %s", code, got)
	}

	// The next upload updates the same element and moves only Diego.
	insertTestEmailVersion(t, dbpool, emailID, superAdmin.Email, "manual")
	code, response = send(http.MethodPost, "/crm-list", `{"version":2}`)
	if got := robotState(response); code != http.StatusOK || got != "Pedro:- Diego:2L" {
		t.Fatalf("expected Diego on version 2, got %d %s", code, got)
	}
	if list.ids[1] != 77 {
		t.Fatalf("expected the kept element ID to be updated, got %d", list.ids[1])
	}
	var summary string
	if err := dbpool.QueryRow(ctx, `
		SELECT metadata->>'robots' || ' ' || (metadata->>'list') FROM email_events WHERE email_id = $1 AND action = $2 ORDER BY created_at DESC LIMIT 1;
	`, emailID, emailEventUploaded).Scan(&summary); err != nil || summary != "Diego true" {
		t.Fatalf("expected the upload event to name Diego, got %q (%v)", summary, err)
	}

	code, response = send(http.MethodPatch, "/list-robots", `{"robots":["Diego"],"from_list":false}`)
	if got := robotState(response); code != http.StatusOK || got != "Pedro:- Diego:2" {
		t.Fatalf("expected Diego back to a pasted copy keeping its mark, got %d %s", code, got)
	}

	// A refusal of the portal leaves everything as it was.
	list.fail = true
	if code, _ := send(http.MethodPost, "/crm-list", `{"version":2}`); code != http.StatusBadGateway {
		t.Fatalf("expected 502 when the portal refuses, got %d", code)
	}

	useFakeCRMList(t, nil)
	if code, _ := send(http.MethodPost, "/crm-list", `{"version":2}`); code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 without a configured list, got %d", code)
	}
}

func TestUploadToCRMListWritesInternalExpressions(t *testing.T) {
	dbpool := testDBPool(t)
	ctx := context.Background()
	superAdmin := createTestUserWithRole(t, dbpool, "super_admin")
	board := createTestBoard(t, dbpool, "email-crm-list-expressions-test", []string{"registered"})
	if _, err := dbpool.Exec(ctx, `
		INSERT INTO bitrix_variables (position, label, expression, list_expression)
		VALUES (990, 'Booking link', '{{Test person: Booking link}}', '{=Document:ASSIGNED_BY.UF_USR_1}'),
			(991, 'Phone', '{{Test person: Phone}}', '');
	`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = dbpool.Exec(context.Background(), `DELETE FROM bitrix_variables WHERE position IN (990, 991);`)
		_, _ = dbpool.Exec(context.Background(), `DELETE FROM email_events WHERE email_id IN (SELECT id FROM emails WHERE sequence = $1);`, board)
		_, _ = dbpool.Exec(context.Background(), `DELETE FROM emails WHERE sequence = $1;`, board)
	})
	var emailID string
	if err := dbpool.QueryRow(ctx, `
		INSERT INTO emails (slug, title, sequence, stage, sort_order, language, variant, original_html, template_html, review_status, subject)
		VALUES ('email-crm-list-expressions-test', 'Welcome', $1, 'registered', 101, 'en', 'new', '<p>x</p>',
			'<p><a href="{{Test person: Booking link}}">Book</a> © {{=date(''Y'')}}</p>', 'ready', 'Hi from {{Test person: Booking link}}')
		RETURNING id;
	`, board).Scan(&emailID); err != nil {
		t.Fatal(err)
	}
	insertTestEmailVersion(t, dbpool, emailID, superAdmin.Email, "manual")

	list := &fakeCRMList{}
	useFakeCRMList(t, list)
	router := chi.NewRouter()
	RegisterEmailRoutes(router, dbpool)
	upload := func() *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/emails/"+emailID+"/crm-list", strings.NewReader(`{"version":1}`))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, withAuthUser(request, superAdmin))
		return response
	}

	if response := upload(); response.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", response.Code, response.Body.String())
	}
	saved := list.saved[0]
	if !strings.Contains(saved.HTML, `href="{=Document:ASSIGNED_BY.UF_USR_1}"`) || !strings.Contains(saved.HTML, `{{=date('Y')}}`) {
		t.Fatalf("expected the internal form and the calculated expression kept, got %s", saved.HTML)
	}
	if saved.Subject != "Hi from {=Document:ASSIGNED_BY.UF_USR_1}" {
		t.Fatalf("expected the internal form in the subject, got %q", saved.Subject)
	}

	// A changed internal form reaches the list by uploading the same version again.
	if _, err := dbpool.Exec(ctx, `UPDATE bitrix_variables SET list_expression = '{=Document:ASSIGNED_BY.UF_USR_2}' WHERE position = 990;`); err != nil {
		t.Fatal(err)
	}
	if response := upload(); response.Code != http.StatusOK || !strings.Contains(list.saved[1].HTML, "UF_USR_2") {
		t.Fatalf("expected the same version uploaded again with the new form, got %d", response.Code)
	}

	// A variable with no internal form stops the upload and is named.
	if _, err := dbpool.Exec(ctx, `UPDATE emails SET subject = 'Call {{Test person: Phone}}' WHERE id = $1;`, emailID); err != nil {
		t.Fatal(err)
	}
	response := upload()
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "{{Test person: Phone}}") {
		t.Fatalf("expected 422 naming the variable, got %d: %s", response.Code, response.Body.String())
	}
	if len(list.saved) != 2 {
		t.Fatalf("expected nothing written to the list, got %d writes", len(list.saved))
	}
}

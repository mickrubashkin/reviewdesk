// Package crmlist keeps each email's HTML in an element of a Bitrix24
// universal list. A stage robot reads the element ("Get list element
// information") and its "Send email" robot takes the body from it, so an
// upload to the list reaches every robot that reads from it (ADR 0002).
package crmlist

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// List is one universal list, written through an inbound webhook of a service
// user whose rights cover only that list. It is the only place ReviewDesk
// writes to Bitrix24.
type List struct {
	WebhookURL      string
	TypeID          string
	ID              int
	HTMLProperty    string
	SubjectProperty string
	Client          *http.Client
}

// FromEnv returns the list of BITRIX_LIST_WEBHOOK_URL, BITRIX_LIST_ID and
// BITRIX_LIST_HTML_PROPERTY (e.g. PROPERTY_98), with the optional
// BITRIX_LIST_SUBJECT_PROPERTY and BITRIX_LIST_TYPE (default "lists"), or
// false when one of the required ones is unset.
func FromEnv() (*List, bool) {
	id, _ := strconv.Atoi(strings.TrimSpace(os.Getenv("BITRIX_LIST_ID")))
	list := &List{
		WebhookURL:      strings.TrimRight(strings.TrimSpace(os.Getenv("BITRIX_LIST_WEBHOOK_URL")), "/"),
		TypeID:          strings.TrimSpace(os.Getenv("BITRIX_LIST_TYPE")),
		ID:              id,
		HTMLProperty:    strings.TrimSpace(os.Getenv("BITRIX_LIST_HTML_PROPERTY")),
		SubjectProperty: strings.TrimSpace(os.Getenv("BITRIX_LIST_SUBJECT_PROPERTY")),
	}
	if list.WebhookURL == "" || list.ID <= 0 || list.HTMLProperty == "" {
		return nil, false
	}
	if list.TypeID == "" {
		list.TypeID = "lists"
	}
	return list, true
}

// Element is what ReviewDesk keeps in the list for one email. Code is unique
// in the list and lets a lost element ID be found again.
type Element struct {
	Code    string
	Name    string
	HTML    string
	Subject string
}

// Escape turns HTML into the form the list's HTML property must hold. The
// robot hands the property's text form to "Send email", which decodes the
// entities: raw markup would come out stripped to text.
func Escape(markup string) string {
	return escaper.Replace(markup)
}

// escaper is the escaping proven on the portal: the four characters
// htmlspecialchars turns into named entities. Apostrophes stay as they are.
var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")

// Save writes the element and returns its ID: the element with id when it is
// set, else the one with the element's code, else a new one.
func (l *List) Save(ctx context.Context, id int64, element Element) (int64, error) {
	fields := map[string]any{
		"NAME":         element.Name,
		l.HTMLProperty: map[string]any{"TEXT": Escape(element.HTML), "TYPE": "HTML"},
	}
	if l.SubjectProperty != "" {
		fields[l.SubjectProperty] = element.Subject
	}

	if id <= 0 {
		found, err := l.find(ctx, element.Code)
		if err != nil {
			return 0, err
		}
		id = found
	}
	if id <= 0 {
		var created json.Number
		if err := l.call(ctx, "lists.element.add", l.params(map[string]any{"ELEMENT_CODE": element.Code, "FIELDS": fields}), &created); err != nil {
			return 0, err
		}
		newID, err := created.Int64()
		if err != nil || newID <= 0 {
			return 0, fmt.Errorf("lists.element.add: unexpected element id %q", created)
		}
		return newID, nil
	}
	var updated bool
	if err := l.call(ctx, "lists.element.update", l.params(map[string]any{"ELEMENT_ID": id, "FIELDS": fields}), &updated); err != nil {
		return 0, err
	}
	if !updated {
		return 0, errors.New("lists.element.update: the portal did not update the element")
	}
	return id, nil
}

func (l *List) find(ctx context.Context, code string) (int64, error) {
	var elements []struct {
		ID json.Number `json:"ID"`
	}
	if err := l.call(ctx, "lists.element.get", l.params(map[string]any{"ELEMENT_CODE": code}), &elements); err != nil {
		return 0, err
	}
	if len(elements) == 0 {
		return 0, nil
	}
	return elements[0].ID.Int64()
}

func (l *List) params(extra map[string]any) map[string]any {
	params := map[string]any{"IBLOCK_TYPE_ID": l.TypeID, "IBLOCK_ID": l.ID}
	maps.Copy(params, extra)
	return params
}

// call runs one REST method. Errors never include the webhook URL, which is
// a secret.
func (l *List) call(ctx context.Context, method string, params map[string]any, result any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, l.WebhookURL+"/"+method+".json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%s: build request", method)
	}
	request.Header.Set("Content-Type", "application/json")
	client := l.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	response, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%s: request failed", method)
	}
	defer response.Body.Close()

	var decoded struct {
		Result           json.RawMessage `json:"result"`
		Error            string          `json:"error"`
		ErrorDescription string          `json:"error_description"`
	}
	decoder := json.NewDecoder(response.Body)
	decoder.UseNumber()
	if err := decoder.Decode(&decoded); err != nil {
		return fmt.Errorf("%s: unexpected response (HTTP %d)", method, response.StatusCode)
	}
	if decoded.Error != "" {
		return fmt.Errorf("%s: %s %s", method, decoded.Error, decoded.ErrorDescription)
	}
	resultDecoder := json.NewDecoder(bytes.NewReader(decoded.Result))
	resultDecoder.UseNumber()
	if err := resultDecoder.Decode(result); err != nil {
		return fmt.Errorf("%s: unexpected result", method)
	}
	return nil
}

package emails

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mickrubashkin/reviewdesk/apps/api/internal/core/auth"
	"github.com/mickrubashkin/reviewdesk/apps/api/internal/core/crmlist"
	"github.com/mickrubashkin/reviewdesk/apps/api/internal/emailedit"
)

// crmListSaver writes an email's element to the CRM list.
type crmListSaver interface {
	Save(ctx context.Context, id int64, element crmlist.Element) (int64, error)
}

// openCRMList returns the CRM list configured in the environment; tests
// replace it.
var openCRMList = func() (crmListSaver, bool) {
	list, ok := crmlist.FromEnv()
	if !ok {
		return nil, false
	}
	return list, true
}

// CRMList is the email's element in the CRM list: the ID robots are set up
// with and the version it holds.
type CRMList struct {
	Configured      bool       `json:"configured"`
	ElementID       *int64     `json:"element_id"`
	Version         *int       `json:"version"`
	UploadedAt      *time.Time `json:"uploaded_at"`
	UploadedByEmail *string    `json:"uploaded_by_email"`
}

func loadCRMList(q pgx.Row) (CRMList, error) {
	_, configured := openCRMList()
	list := CRMList{Configured: configured}
	err := q.Scan(&list.ElementID, &list.Version, &list.UploadedAt, &list.UploadedByEmail)
	return list, err
}

const crmListColumns = `crm_list_element_id, crm_list_version, crm_list_uploaded_at, crm_list_uploaded_by_email`

type crmListResponse struct {
	CRMList      CRMList       `json:"crm_list"`
	UploadRobots []RobotUpload `json:"upload_robots"`
}

func writeCRMListResponse(ctx context.Context, w http.ResponseWriter, tx pgx.Tx, emailID string) bool {
	var response crmListResponse
	list, err := loadCRMList(tx.QueryRow(ctx, `SELECT `+crmListColumns+` FROM emails WHERE id = $1;`, emailID))
	if err != nil {
		http.Error(w, "failed to update email", http.StatusInternalServerError)
		return false
	}
	response.CRMList = list
	var robotsJSON []byte
	if err := tx.QueryRow(ctx, `SELECT robots FROM email_upload_summary WHERE email_id = $1;`, emailID).Scan(&robotsJSON); err != nil {
		http.Error(w, "failed to update email", http.StatusInternalServerError)
		return false
	}
	if err := json.Unmarshal(robotsJSON, &response.UploadRobots); err != nil {
		http.Error(w, "failed to update email", http.StatusInternalServerError)
		return false
	}
	if err := tx.Commit(ctx); err != nil {
		http.Error(w, "failed to update email", http.StatusInternalServerError)
		return false
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
	return true
}

type uploadToCRMListRequest struct {
	// Version is the version the CRM operator saw; when the email was saved
	// again since, the upload is refused.
	Version int `json:"version"`
}

// uploadToCRMListHandler writes the current version of a ready email into
// its element of the CRM list, creating the element the first time. Every
// robot set up to read from the list gets the version as uploaded.
func uploadToCRMListHandler(dbpool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := auth.FromRequest(r)
		if !ok || !auth.IsSuperAdmin(user) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		list, configured := openCRMList()
		if !configured {
			http.Error(w, "the CRM list is not configured on this server", http.StatusServiceUnavailable)
			return
		}
		var request uploadToCRMListRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Version <= 0 {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}

		ctx := r.Context()
		tx, err := dbpool.Begin(ctx)
		if err != nil {
			http.Error(w, "failed to update email", http.StatusInternalServerError)
			return
		}
		defer tx.Rollback(ctx)

		id := chi.URLParam(r, "id")
		var slug, title, reviewStatus, templateHTML, subject, name string
		var preheader *string
		var editableFieldsJSON []byte
		var latestVersion *int
		var elementID *int64
		err = tx.QueryRow(ctx, `
			SELECT e.slug, e.title, e.review_status, e.template_html, coalesce(e.subject, ''), e.preheader, e.editable_fields,
				(SELECT max(version_number) FROM email_versions WHERE email_id = e.id),
				e.crm_list_element_id,
				concat_ws(' · ', nullif(b.name, ''), nullif(e.stage, ''), e.title, upper(e.language), nullif(br.name, ''), nullif(e.variant, 'new'))
			FROM emails e
			LEFT JOIN boards b ON b.key = e.sequence
			LEFT JOIN board_regions br ON br.board_key = e.sequence AND br.key = e.region_key
			WHERE e.id = $1 AND e.archived_at IS NULL
			FOR UPDATE OF e;
		`, id).Scan(&slug, &title, &reviewStatus, &templateHTML, &subject, &preheader, &editableFieldsJSON, &latestVersion, &elementID, &name)
		if errors.Is(err, pgx.ErrNoRows) {
			http.Error(w, "email not found", http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, "failed to update email", http.StatusInternalServerError)
			return
		}
		if !isApprovedEmailReviewStatus(reviewStatus) {
			http.Error(w, "mark the email ready before uploading it to the CRM list", http.StatusConflict)
			return
		}
		if latestVersion == nil || *latestVersion != request.Version {
			http.Error(w, "the email changed since you opened it, check the current version", http.StatusConflict)
			return
		}

		var editableFields emailedit.EditableFields
		if err := json.Unmarshal(editableFieldsJSON, &editableFields); err != nil {
			http.Error(w, "invalid editable fields", http.StatusInternalServerError)
			return
		}
		html, err := emailedit.RenderEditableHTMLWithMetadata(templateHTML, editableFields, emailedit.RenderMetadata{
			Preheader: stringFromPointer(preheader),
			Subject:   subject,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "failed to render email %s: %v\n", id, err)
			http.Error(w, "failed to render email", http.StatusInternalServerError)
			return
		}

		html, subject, missing, err := listExpressions(ctx, tx, html, subject)
		if err != nil {
			http.Error(w, "failed to load the Bitrix variables", http.StatusInternalServerError)
			return
		}
		if len(missing) > 0 {
			http.Error(w, "Bitrix24 fills these in only in the internal form, which they lack: "+strings.Join(missing, ", ")+
				". Add it to the variable in Settings → Content → Bitrix variables.", http.StatusUnprocessableEntity)
			return
		}

		// The row stays locked while the portal answers, so no save slips in
		// between the version checked and the version written.
		var knownID int64
		if elementID != nil {
			knownID = *elementID
		}
		saveCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		savedID, err := list.Save(saveCtx, knownID, crmlist.Element{Code: "reviewdesk-" + id, Name: name, HTML: html, Subject: subject})
		cancel()
		if err != nil {
			fmt.Fprintf(os.Stderr, "crm list upload of email %s failed: %v\n", id, err)
			http.Error(w, "Bitrix24 did not take the email: "+err.Error(), http.StatusBadGateway)
			return
		}

		if _, err := tx.Exec(ctx, `
			UPDATE emails
			SET crm_list_element_id = $2, crm_list_version = $3, crm_list_uploaded_at = now(), crm_list_uploaded_by_email = $4
			WHERE id = $1;
		`, id, savedID, *latestVersion, user.Email); err != nil {
			http.Error(w, "failed to update email", http.StatusInternalServerError)
			return
		}
		linked, err := linkedListRobots(ctx, tx, id)
		if err != nil {
			http.Error(w, "failed to update email", http.StatusInternalServerError)
			return
		}
		if err := markRobotsUploaded(ctx, tx, id, linked, *latestVersion, user.Email); err != nil {
			http.Error(w, "failed to update email", http.StatusInternalServerError)
			return
		}

		metadata := map[string]any{"version": strconv.Itoa(*latestVersion), "list": "true", "element_id": strconv.FormatInt(savedID, 10)}
		if names := robotNames(linked); names != "" {
			metadata["robots"] = names
		}
		if err := InsertEmailEvent(ctx, tx, EmailEventParam{
			ActorUserID: user.ID,
			ActorEmail:  user.Email,
			Action:      emailEventUploaded,
			EmailID:     &id,
			EmailSlug:   &slug,
			EmailTitle:  &title,
			Metadata:    metadata,
		}); err != nil {
			http.Error(w, "failed to record email event", http.StatusInternalServerError)
			return
		}
		writeCRMListResponse(ctx, w, tx, id)
	}
}

type setListRobotsRequest struct {
	Robots   []string `json:"robots"`
	FromList bool     `json:"from_list"`
}

// setListRobotsHandler records that robots of an email were set up to read
// it from the CRM list, or went back to a pasted copy. A robot that starts
// reading from the list has the list's version from then on.
func setListRobotsHandler(dbpool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := auth.FromRequest(r)
		if !ok || !auth.IsSuperAdmin(user) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var request setListRobotsRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Robots) == 0 {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}

		ctx := r.Context()
		tx, err := dbpool.Begin(ctx)
		if err != nil {
			http.Error(w, "failed to update email", http.StatusInternalServerError)
			return
		}
		defer tx.Rollback(ctx)

		id := chi.URLParam(r, "id")
		var slug, title string
		var listVersion *int
		var elementID *int64
		err = tx.QueryRow(ctx, `
			SELECT slug, title, crm_list_version, crm_list_element_id FROM emails WHERE id = $1 AND archived_at IS NULL FOR UPDATE;
		`, id).Scan(&slug, &title, &listVersion, &elementID)
		if errors.Is(err, pgx.ErrNoRows) {
			http.Error(w, "email not found", http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, "failed to update email", http.StatusInternalServerError)
			return
		}
		robots, err := emailRobots(ctx, tx, id)
		if err != nil {
			http.Error(w, "failed to update email", http.StatusInternalServerError)
			return
		}
		for _, robot := range request.Robots {
			if !slices.Contains(robots, robot) {
				http.Error(w, fmt.Sprintf("%q is not a robot of the email's region", robot), http.StatusBadRequest)
				return
			}
		}

		action := emailEventListRobotsUnlinked
		if request.FromList {
			if elementID == nil || listVersion == nil {
				http.Error(w, "upload the email to the CRM list first: the robot needs its element ID", http.StatusConflict)
				return
			}
			action = emailEventListRobotsLinked
			_, err = tx.Exec(ctx, `
				INSERT INTO email_list_robots (email_id, robot, linked_by_email)
				SELECT $1, robot, $3 FROM unnest($2::text[]) AS robot
				ON CONFLICT (email_id, robot) DO NOTHING;
			`, id, request.Robots, user.Email)
			if err == nil {
				err = markRobotsUploaded(ctx, tx, id, request.Robots, *listVersion, user.Email)
			}
		} else {
			_, err = tx.Exec(ctx, `DELETE FROM email_list_robots WHERE email_id = $1 AND robot = ANY($2);`, id, request.Robots)
		}
		if err != nil {
			http.Error(w, "failed to update email", http.StatusInternalServerError)
			return
		}

		metadata := map[string]any{}
		if names := robotNames(request.Robots); names != "" {
			metadata["robots"] = names
		}
		if err := InsertEmailEvent(ctx, tx, EmailEventParam{
			ActorUserID: user.ID,
			ActorEmail:  user.Email,
			Action:      action,
			EmailID:     &id,
			EmailSlug:   &slug,
			EmailTitle:  &title,
			Metadata:    metadata,
		}); err != nil {
			http.Error(w, "failed to record email event", http.StatusInternalServerError)
			return
		}
		writeCRMListResponse(ctx, w, tx, id)
	}
}

// linkedListRobots lists the email's current robots that read it from the
// CRM list, in the region's order.
func linkedListRobots(ctx context.Context, tx pgx.Tx, emailID string) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT r.robot FROM email_robots r
		JOIN email_list_robots l ON l.email_id = r.email_id AND l.robot = r.robot
		WHERE r.email_id = $1
		ORDER BY r.sort;
	`, emailID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func markRobotsUploaded(ctx context.Context, tx pgx.Tx, emailID string, robots []string, version int, byEmail string) error {
	if len(robots) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO email_robot_uploads (email_id, robot, version, uploaded_by_email)
		SELECT $1, robot, $3, $4 FROM unnest($2::text[]) AS robot
		ON CONFLICT (email_id, robot) DO UPDATE
		SET version = EXCLUDED.version, uploaded_at = now(), uploaded_by_email = EXCLUDED.uploaded_by_email;
	`, emailID, robots, version, byEmail)
	return err
}

// listExpressions writes the Bitrix variables in the HTML and the subject in
// their internal form, the only one "Send email" evaluates in a value read from
// the list. It returns the display forms with no internal form.
func listExpressions(ctx context.Context, tx pgx.Tx, html, subject string) (string, string, []string, error) {
	rows, err := tx.Query(ctx, `SELECT expression, list_expression FROM bitrix_variables;`)
	if err != nil {
		return "", "", nil, err
	}
	internal := map[string]string{}
	for rows.Next() {
		var expression, listExpression string
		if err := rows.Scan(&expression, &listExpression); err != nil {
			rows.Close()
			return "", "", nil, err
		}
		internal[expression] = listExpression
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", "", nil, err
	}
	html, missing := crmlist.InternalExpressions(html, internal)
	subject, missingInSubject := crmlist.InternalExpressions(subject, internal)
	for _, expression := range missingInSubject {
		if !slices.Contains(missing, expression) {
			missing = append(missing, expression)
		}
	}
	return html, subject, missing, nil
}

-- +goose Up
-- An email's HTML can live in an element of a Bitrix24 universal list, which
-- stage robots read instead of a pasted copy (#223, ADR 0002). The email keeps
-- the element's ID and the version last uploaded to it.
ALTER TABLE emails
  ADD COLUMN crm_list_element_id BIGINT,
  ADD COLUMN crm_list_version INTEGER,
  ADD COLUMN crm_list_uploaded_at TIMESTAMPTZ,
  ADD COLUMN crm_list_uploaded_by_email TEXT;

-- Robots of an email set up to read it from the list. An upload to the list
-- is an upload to each of them; the other robots are still pasted by hand.
CREATE TABLE email_list_robots (
  email_id UUID NOT NULL REFERENCES emails (id) ON DELETE CASCADE,
  robot TEXT NOT NULL,
  linked_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  linked_by_email TEXT NOT NULL,
  PRIMARY KEY (email_id, robot)
);

CREATE OR REPLACE VIEW email_upload_summary AS
SELECT r.email_id,
  json_agg(json_build_object(
    'robot', r.robot,
    'version', u.version,
    'uploaded_at', u.uploaded_at,
    'uploaded_by_email', u.uploaded_by_email,
    'from_list', l.robot IS NOT NULL
  ) ORDER BY r.sort) AS robots,
  min(u.version) AS uploaded_version,
  min(u.uploaded_at) AS uploaded_at
FROM email_robots r
LEFT JOIN email_robot_uploads u ON u.email_id = r.email_id AND u.robot = r.robot
LEFT JOIN email_list_robots l ON l.email_id = r.email_id AND l.robot = r.robot
GROUP BY r.email_id;

-- +goose Down
CREATE OR REPLACE VIEW email_upload_summary AS
SELECT r.email_id,
  json_agg(json_build_object(
    'robot', r.robot,
    'version', u.version,
    'uploaded_at', u.uploaded_at,
    'uploaded_by_email', u.uploaded_by_email
  ) ORDER BY r.sort) AS robots,
  min(u.version) AS uploaded_version,
  min(u.uploaded_at) AS uploaded_at
FROM email_robots r
LEFT JOIN email_robot_uploads u ON u.email_id = r.email_id AND u.robot = r.robot
GROUP BY r.email_id;

DROP TABLE email_list_robots;

ALTER TABLE emails
  DROP COLUMN crm_list_uploaded_by_email,
  DROP COLUMN crm_list_uploaded_at,
  DROP COLUMN crm_list_version,
  DROP COLUMN crm_list_element_id;

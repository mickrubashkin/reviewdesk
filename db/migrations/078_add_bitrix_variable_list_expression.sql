-- +goose Up
-- The internal form of a Bitrix variable, e.g. {=Document:ASSIGNED_BY.UF_USR_1}.
-- "Send email" evaluates a value read from the CRM list only in this form, so
-- an upload to the list writes it in place of the display form (#227).
ALTER TABLE bitrix_variables ADD COLUMN list_expression TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE bitrix_variables DROP COLUMN list_expression;

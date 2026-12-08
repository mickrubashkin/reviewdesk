# Robots read an email's HTML from a CRM list element that ReviewDesk writes

Pasting each version into every manager's robot by hand is slow, and robots that were missed keep sending old texts. Instead, ReviewDesk keeps one element per email in a Bitrix24 universal list and writes the email's HTML into it on a CRM operator's **Upload to the list**. On the deal stage, the built-in robot "Get list element information" reads the element by its ID, and "Send email" takes its body from the element's HTML property. A robot is set up for this once; after that, every upload to the list reaches it.

- One element per email, not per robot: all robots of an email send the same HTML, and the Bitrix24 expressions in it are filled in per deal at send time.
- In a value read from the list, "Send email" fills in an expression only in its internal form (`{=Document:ASSIGNED_BY.UF_USR_…}`) or a calculated one (`{{=date('Y')}}`); the display form the robot editor shows (`{{Responsible person: …}}`) goes out as literal text (tested 2026-12-07). Only the robot editor turns one into the other, when a robot is saved. So each Bitrix variable keeps its internal form too, the upload writes that form, and an email with a variable that lacks it is not uploaded (#227).
- Only an explicit upload of a ready email writes to the list. Marking an email ready does not, because translators can mark ready too. When an email is edited after an upload, it goes back to draft, and the list keeps the last uploaded version until the next upload.
- The HTML is stored entity-escaped (`& < > "`), in the form `{"TEXT": …, "TYPE": "HTML"}`. The robot hands on the property's text form, which decodes the entities. Raw markup would come out stripped to text.
- Writes go through a separate inbound webhook (`BITRIX_LIST_WEBHOOK_URL`) of a service user whose rights cover only that list. The portal sync webhook stays read-only. This list is the only thing ReviewDesk writes in Bitrix24.
- Robots move to the list one by one. ReviewDesk records which robots of an email read from the list (`email_list_robots`). An upload to the list marks just those robots uploaded, and the others are still pasted and marked by hand.

## Considered Options

- HTML in a smart process field, or returned by our own app robot: "Send email" escapes every substituted value, so the email arrives as markup shown as text (tested 2026-12-03).
- Layout in the robot, texts from a smart process: works, but every layout change still needs a re-paste, and slots must be plain text.
- Editing the stage robots through REST: not possible. Stage automation templates are not exposed in the REST API.
- Pasting into the list through its UI: the list's visual editor autolinks URLs and breaks the `src`/`href` attributes, so the list is written only through REST.

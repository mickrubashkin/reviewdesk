# Paste into Bitrix24 and mark the upload

CRM operators only. The HTML gets into a CRM robot in one of two ways: it is pasted into the robot by hand and the upload is marked in ReviewDesk, or the robot reads it from the email's element in the CRM list, which ReviewDesk writes (see [Upload through the CRM list](#upload-through-the-crm-list)). The list is the only thing ReviewDesk writes in Bitrix24.

## What to upload

**My tasks → To upload to Bitrix24** lists the ready emails some robot does not have in the current version. The board filter for uploads shows the same per board.

## Upload an email

1. Open the email and choose **More → Copy for Bitrix24…**.
2. Copy the HTML and paste it into the robot in Bitrix24.
3. In **Details → Bitrix24**, mark it uploaded for that robot. On a board with regions every manager's robot is marked on its own; **re-upload (name)** shows whose robot lags behind.

After the upload the status line shows **Expected from …**: the robot sends only to deals that enter the stage after it was set up.

## Upload through the CRM list

When the server has a CRM list set up, **Copy for Bitrix24…** has a **CRM list** box. Each email has its own element in the list, and robots set up to read from it get the email with no pasting.

1. Mark the email ready, then press **Upload v*N* to the list**. The first upload creates the email's element, and its ID appears in the box (press it to copy).
2. Set up the robot once, in the stage's automation rules: before its **Send email**, add **Get list element information** with that element ID, and make the email body the element's HTML property.
3. Tick the robot under **Robots that read the email from the list**. It now has the version in the list.

From then on, each **Upload to the list** is an upload to every ticked robot: no pasting, and no marks to set. Robots not ticked are still pasted and marked as above. **Details → Bitrix24** shows **from the CRM list** next to the robots that read from it.

Editing the email after an upload sends it back to draft, and the list keeps the uploaded version until the next upload, so the robots never send a draft. Always write to the list from ReviewDesk: the list's own editor in Bitrix24 breaks the links in the HTML.

### Bitrix variables in the list

In a text read from the list, Bitrix24 fills in a variable only in its internal form, such as `{=Document:ASSIGNED_BY.UF_USR_123}`, not in the form the robot editor shows (`{{Responsible person: Booking link}}`). The upload writes each variable in its internal form, so a super admin adds that form once to every variable used in emails, in **Settings → Content → Bitrix variables** → **Expression for the CRM list**. A field of the deal's responsible person is `{=Document:ASSIGNED_BY.UF_USR_…}`, with the field's code from the user field settings. Until it is there, an email with the variable is not uploaded and the message names the variable. Calculated expressions such as `{{=date('Y')}}` work as they are. After changing a variable's expression for the CRM list, press **Upload v*N* again** on the emails already in the list that use it: the upload writes the same version with the variables as they are now.

## Already sent, but not marked

**My tasks → Already sent by the portal** lists emails the portal sends in the current version that are not marked uploaded. Check and mark them.

When the robots are paired with their senders (see [Robots and senders](#robots-and-senders)), the note names the robots seen sending the version, and **Mark uploaded for (name)** marks just them. Sends from unpaired senders still ask whose robot it was.

## Mark live by hand

For an email the portal sync cannot see (sent some other way, e.g. from the admin panel), a CRM operator can mark it live by hand in **Details**. It shows as **Live (manual)** and no longer asks for an upload: no **to upload** or **re-upload**, and it leaves **My tasks → To upload to Bitrix24**. When you change such an email, paste the new version wherever it is sent from yourself.

## Portal sync

**Settings → Portal sync** imports what the robots actually sent. It runs every night when it is turned on for the board, or by hand. One sync per board runs at a time. Each send (its date, deal and stage, not the text) is kept for 180 days, for the send counts on the emails.

A sync by hand loads the last **Days back** days. To load a long period, such as the first 180 days of history, run it in chunks with **Until days ago**: 180 to 120, then 120 to 60, then 60 to 0. Each chunk is shorter, and a chunk that fails can be run again alone. A chunk only adds sends; the counts on the emails always cover everything kept.


### Robots and senders

The portal tells who sent each email: the manager responsible for the deal. Each robot sends for one manager's deals, so once a robot is paired with that manager's portal user, the sends show which robot has which version.

**Settings → Portal sync → Robots and senders** lists the board's robots (the managers of its regions). Pick each robot's portal user, or press **Pair** to take the suggested one, found by name. Only pairs a CRM operator sets count. **Marks seen sent** shows how many of the robot's upload marks have a send of the email from its deals. A mark without sends is not proof the robot lacks the email: the stage may have had no deals of that manager.

Senders appear for the sends loaded after this was added. To see older ones, load the period again.

## Sends of an email

The **Sends** tab of an email shows how many times the portal sent the email each day, over the last 30, 90 or 180 days, in your time zone. Each color is one text the portal sent: when a re-upload changes the text, the new text gets its own color, so you can see when it started and whether the old one stopped (a robot that was not updated keeps sending the old text). A text is named by the day it was first sent. With more than three texts the older ones are shown together in gray. A CRM operator can open each text in **Portal sync**. The same tab is in the side panel that opens when you click an email on the board. Clicking an email's **Live** badge on the review page, or its sends count on the timeline, opens this tab.

At the top, the tab says when the portal sync last ran for the board. Sends after that are not counted yet: when the line is yellow, the sync is more than a day and a half old, so a quiet chart may just mean the sync has not run.

Under the chart:

- **Sent to N deals** sets the sends against the deals they went to. A deal can get the email more than once when it comes back to the stage or a robot repeats the email. When a deal got the same text twice within a day, a yellow note warns that two robots may be sending the email.
- **By deal stage** counts the sends by the stage the deal was in when the email went out. A stage marked **other stage** mostly sends the emails of another stage of the board: check the robot that sends this email from it. The mark appears only when the email also went out from a stage of its own, since an email sent only from one stage may just sit in a stage of the board named differently.
- **Versions of this slot** sets the email against the other emails of its slot over the same period: the old and new versions in its language, or, on a board with regions, each region's email, the reference first. Each row has the sends, the deals and the last send ever seen, so you can tell whether an old text is still going out. It appears when the slot has more than one such email, also when this email itself was not sent.

## Robots that send different texts

Each manager of a region has a robot of their own. When one of them still has an older text, the email goes out in two texts at once, and upload marks cannot show it: they say what was pasted, not what goes out.

An email whose robots sent more than one text over the last 14 days gets a red **2 texts** mark in the Matrix and Timeline views and on its review page. Hover it to see the texts, named by the day each was first sent; click it to open the **Sends** tab, where each text has its own color. A text that stopped once the new one started does not count: that is a re-upload done right, with the old text's last sends trailing off.

**My tasks → Robots disagree** lists these emails for CRM operators, and the morning digest in the owner's chat names them per board, with a link to each one's sends. Compare the texts in **Portal sync**, find the robot that still has the old one and paste the current version into it.

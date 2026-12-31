---
name: google-workspace
domain: google.com
sources:
  - https://knowledge.workspace.google.com/admin/domains/set-up-mx-records-for-google-workspace
  - https://knowledge.workspace.google.com/admin/security/set-up-spf
records:
  - {name: "@", type: MX, value: smtp.google.com, priority: 1}
  - {name: "@", type: TXT, value: "v=spf1 include:_spf.google.com ~all"}
ask_user:
  - {name: google._domainkey, type: TXT, note: Your DKIM key from the Google Admin console}
---

# Google Workspace

Google makes a DKIM key for each account, so copy yours from your current DNS. If you have none, sign in to the Google Admin console as an administrator, open Apps, then Google Workspace, then Gmail, then Authenticate email, and generate a key.

Domains set up before 2023 often have five MX records, such as aspmx.l.google.com. Google now needs only the one above.

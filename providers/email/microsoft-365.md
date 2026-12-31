---
name: microsoft-365
domain: microsoft.com
sources:
  - https://learn.microsoft.com/en-us/microsoft-365/networking/external-domain-name-system-records?view=o365-worldwide
records:
  - {name: "@", type: TXT, value: "v=spf1 include:spf.protection.outlook.com -all"}
  - {name: autodiscover, type: CNAME, value: autodiscover.outlook.com}
ask_user:
  - {name: "@", type: MX, note: Your mail server from the Microsoft 365 admin center}
  - {name: selector1._domainkey, type: CNAME, note: Your first DKIM record from the Microsoft Defender portal}
  - {name: selector2._domainkey, type: CNAME, note: Your second DKIM record from the Microsoft Defender portal}
---

# Microsoft 365

Microsoft gives each domain a mail server of its own, so copy the MX record from your current DNS. To look it up, sign in to the Microsoft 365 admin center, open Settings, then Domains, select your domain and open DNS records.

The two DKIM records differ for each account too. They are in the Microsoft Defender portal, on the DKIM page of the email authentication settings.

If you use Teams or manage devices with Microsoft 365, the DNS records page lists more records. Copy those as well.

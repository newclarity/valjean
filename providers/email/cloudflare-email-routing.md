---
name: cloudflare-email-routing
domain: cloudflare.com
sources:
  - https://developers.cloudflare.com/email-service/configuration/domains/
provider_adds:
  - {name: "@", type: MX}
  - {name: "@", type: TXT, value: "v=spf1 include:_spf.mx.cloudflare.net ~all"}
  - {name: cf2024-1._domainkey, type: TXT}
before_switching: Turn on Email Routing for the domain in the Cloudflare dashboard, and add the addresses to forward.
---

# Cloudflare Email Routing

This free service forwards email for your domain to an inbox you already have. It doesn't store email, and you can't send from it.

Cloudflare adds the mail records itself when you turn Email Routing on, and locks them. It refuses while another provider's mail records are there, so Valjean doesn't create any.

After Valjean has added the domain to Cloudflare, open the domain in the Cloudflare dashboard, go to Email Routing, and turn it on. Add a rule for each address that should get email. Email to an address without a rule is rejected.

If your email is at your old web host today, save the old messages before you close that account.

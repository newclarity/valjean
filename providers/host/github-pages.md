---
name: github-pages
domain: github.com
sources:
  - https://docs.github.com/en/pages/configuring-a-custom-domain-for-your-github-pages-site/managing-a-custom-domain-for-your-github-pages-site
records:
  - {name: "@", type: A, value: 185.199.108.153}
  - {name: "@", type: A, value: 185.199.109.153}
  - {name: "@", type: A, value: 185.199.110.153}
  - {name: "@", type: A, value: 185.199.111.153}
  - {name: "@", type: AAAA, value: "2606:50c0:8000::153"}
  - {name: "@", type: AAAA, value: "2606:50c0:8001::153"}
  - {name: "@", type: AAAA, value: "2606:50c0:8002::153"}
  - {name: "@", type: AAAA, value: "2606:50c0:8003::153"}
  - {name: www, type: CNAME, value: "{account}.github.io"}
---

# GitHub Pages

The account is the GitHub user or organization that owns the site's repository.

Before you switch nameservers, open the repository on GitHub, go to Settings, then Pages, and enter your domain under Custom domain.

After the switch, GitHub gets an HTTPS certificate for the domain, which can take up to an hour. When it has one, select Enforce HTTPS on the same page.

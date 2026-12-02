---
title: "Enterprise"
description: "Open agent infrastructure that fits your architecture, your deployment requirements and the way your organization works."
type: enterprise
params:
  ui:
    sidebar_menu_disable: true
    breadcrumb_disable: true
---

Robotelos is an open source platform under the Apache License 2.0. Your organization can run it on its own infrastructure, on premises or in a private cloud: the Control Plane, the Data Plane and the gateway need PostgreSQL, an OpenID Connect identity provider and a Kubernetes cluster. Accounts, agents, conversations and the execution ledger stay in your databases, credentials stay references into your secret store, and you choose which model providers and MCP servers your agents may reach. The contracts between the parts are open, so hosts and transports can be replaced.

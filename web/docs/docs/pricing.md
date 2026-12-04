---
sidebar_position: 8
title: Pricing Philosophy
description: Every feature of a self-hosted SolidPing is free. Organizations with more than 30 users are asked to buy a license.
---

# Pricing Philosophy

SolidPing is open source under the [AGPL-3.0](https://github.com/fclairamb/solidping/blob/main/LICENSE). This page explains what is free, what we ask large teams to pay for, and why.

## The short version

- **Every feature is free on a self-hosted SolidPing.** There is no "enterprise edition" and no feature held back for a paid plan: SSO, SAML, LDAP, private locations, status pages, on-call and white-labeling are all in the same binary.
- **There is no limit on what you monitor.** Checks, check frequency, agents, status pages and custom domains are unlimited.
- **An organization with more than 30 users is asked to buy a license**, at €100 per month.

## Why no feature gating

Locking features behind plans makes more money, and it makes the product worse. Single sign-on kept for the top plan is the usual example: security becomes a luxury. Each locked feature is also one that most users never try, never report bugs on and never improve.

We would rather have one product that everyone runs in full.

## Why users, and not checks

A project still needs revenue to last. The question is who should provide it. Our answer: the organizations that use SolidPing heavily.

Heavy use is easier to define by people than by checks:

- **A limit on checks pushes you to monitor less.** That is the opposite of what a monitoring tool should encourage. Add a check for everything you care about.
- **The number of users follows the size of the organization.** A team of 5 and a company with 200 people logging in do not get the same value out of SolidPing, and do not have the same means.

Most teams never reach 30 users, and never pay anything. That is the intent.

## How the limit works

A self-hosted organization starts with a limit of 30 members. The count covers every member of the organization, however they joined (SSO, invitation, email). You can see it in the dashboard under your organization's **Usage** page.

The limit is a marker, not a lock. An organization admin can raise it at any time with the [`sp` CLI](./cli.md):

```bash
sp --url https://solidping.example.com auth login
sp --url https://solidping.example.com entitlements get --usage
sp --url https://solidping.example.com entitlements patch --max-users 100
```

There is no license key and no call home. If your organization goes past 30 users, we trust you to buy a license. SolidPing is AGPL software: nothing technical stops you from removing the limit, and we prefer to say so plainly.

## Buying a license

Open a thread in [GitHub Discussions](https://github.com/fclairamb/solidping/discussions) and we will get back to you. A license is the way to fund the project you depend on, and the place to ask for an invoice, a support contact or commercial terms.

## What about the hosted service

The hosted SolidPing runs on infrastructure we pay for, so its plans carry quotas (checks, check rate, seats, SMS and voice volume) that a self-hosted instance does not have. The principle above applies to the software you run yourself.

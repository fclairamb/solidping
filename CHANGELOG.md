# Changelog

## [0.78.1](https://github.com/solidping/solidping/compare/v0.78.0...v0.78.1) (2026-12-26)


### Bug Fixes

* **security:** the sign-up emails sent to one address are capped at 5 per 24 hours, without revealing whether the address has an account ([#1846](https://github.com/solidping/solidping/issues/1846)) ([95ab3e5](https://github.com/solidping/solidping/commit/95ab3e56126cb57231cb236ec40bd2668709d95b))
* **security:** the session token of the billing portal is no longer sent to analytics, and leaves the address bar when the dashboard loads ([#1842](https://github.com/solidping/solidping/issues/1842)) ([0b4743f](https://github.com/solidping/solidping/commit/0b4743f0bd86ab4595be35f5a3ebada9fd638043))
* **auth:** signing in before confirming the email address says to confirm it, instead of "Invalid credentials", and the confirmation email can be sent again ([#1844](https://github.com/solidping/solidping/issues/1844)) ([462a2fa](https://github.com/solidping/solidping/commit/462a2fa743aef47f014ff17acf8f238d2ad3ab9f))
* **auth:** accepting an invitation to an organization that reached its user limit no longer creates an account that belongs to no organization ([#1837](https://github.com/solidping/solidping/issues/1837)) ([ed9484a](https://github.com/solidping/solidping/commit/ed9484a8c0e3659850df38674c2c27381c93779f))
* **escalation:** an escalation email refused by a temporary SMTP error is retried instead of being lost ([#1840](https://github.com/solidping/solidping/issues/1840)) ([52d6241](https://github.com/solidping/solidping/commit/52d624171f303ae55e5e3daf3c5f8b5521ae6839))
* **checks:** a URL pasted as a host is reduced to its host and port, and a DNS server without a port uses port 53 ([#1845](https://github.com/solidping/solidping/issues/1845)) ([3ca1d3b](https://github.com/solidping/solidping/commit/3ca1d3b179cff069959aeaa3447b1b5ae5ee5909))
* **dashboard:** the Year period of the response time chart is drawn for a recent check, instead of staying empty ([#1843](https://github.com/solidping/solidping/issues/1843)) ([3b131b4](https://github.com/solidping/solidping/commit/3b131b4649c074df582966bfac79ca41048345cd))
* **dashboard:** the page fits beside the open sidebar on a tablet or a narrow window, instead of being cut off on the right ([#1841](https://github.com/solidping/solidping/issues/1841)) ([55a67be](https://github.com/solidping/solidping/commit/55a67be7a9939712189c5fd1219660a652b2ee47))
* **docs:** the old `docs.solidping.io/docs/` links work again, and a version bump no longer breaks the translation check ([#1851](https://github.com/solidping/solidping/issues/1851), [#1829](https://github.com/solidping/solidping/issues/1829)) ([846001b](https://github.com/solidping/solidping/commit/846001b820f91cc6dab4b22f999b68c715856f67), [5e724a5](https://github.com/solidping/solidping/commit/5e724a5e7e3a00edf0d7683d03ffaa35fff1afda))
* **bench:** `make bench-compare`, the resource usage comparison with Uptime Kuma, runs on a Mac ([#1836](https://github.com/solidping/solidping/issues/1836)) ([7332aa4](https://github.com/solidping/solidping/commit/7332aa451704310f8865dad9276c8938e4bd123a))
* **deps:** dependencies updated: Go modules (non-major), goja, `oapi-codegen/runtime` to v1.10.1, and the Fontsource fonts to v6 ([#1833](https://github.com/solidping/solidping/issues/1833), [#1825](https://github.com/solidping/solidping/issues/1825), [#1830](https://github.com/solidping/solidping/issues/1830), [#1835](https://github.com/solidping/solidping/issues/1835), [#1850](https://github.com/solidping/solidping/issues/1850)) ([f2b57dc](https://github.com/solidping/solidping/commit/f2b57dcf21519d0b08da198b649a720de650f6f6), [ff712d2](https://github.com/solidping/solidping/commit/ff712d2ffa9b155bd6479009fdc1c3de2831c949), [82f325a](https://github.com/solidping/solidping/commit/82f325aba88fd74d9a2155df62a712e8c14a369c), [71cac6c](https://github.com/solidping/solidping/commit/71cac6ce511182caf3d17916669859d73b873c32), [241f3ac](https://github.com/solidping/solidping/commit/241f3ac86067f03e468e05c6ec4717a7c69f20c0))


### Performance Improvements

* **checks:** a busy worker claims checks in batches: 32% less CPU on PostgreSQL (server and database) and 16% less on SQLite, measured with 500 HTTP checks every minute ([#1832](https://github.com/solidping/solidping/issues/1832)) ([6f0d023](https://github.com/solidping/solidping/commit/6f0d0233e1d98d4965db4820850d610e05a6fdd6))
* **results:** opening a check page, or listing results without a `periodType`, no longer scans the whole results table ([#1839](https://github.com/solidping/solidping/issues/1839)) ([7c7fd89](https://github.com/solidping/solidping/commit/7c7fd892995c6101e13fcdae42db2110bee8ab5c))
* **checks:** an open check page fetches only the newest results at each refresh, and the fleet watchdog no longer reads every raw result. A member UID that is not valid now answers 404 instead of 500 on PostgreSQL ([#1838](https://github.com/solidping/solidping/issues/1838)) ([c97fb24](https://github.com/solidping/solidping/commit/c97fb2416ce39dd012ce6006f47e921f3fd78cb2))

## [0.78.0](https://github.com/solidping/solidping/compare/v0.77.0...v0.78.0) (2026-12-24)


### Features

* **dashboard:** a Recent failures card lists the checks that had a failed run in the last 24 hours, with the reason, including failures that recovered before opening an incident. Also available at `GET /api/v1/orgs/{org}/checks/recent-failures`. Requested by [@skibbipl](https://github.com/skibbipl) ([#1798](https://github.com/solidping/solidping/issues/1798)) ([aaadb1d](https://github.com/solidping/solidping/commit/aaadb1d89d7245de16270c6f3d7785ba0f2f25f6))
* **dashboard:** the Active incidents card becomes Current issues: it shows the state of each incident on the status pages, and lists the status page entries left open ([#1818](https://github.com/solidping/solidping/issues/1818)) ([8c13f9b](https://github.com/solidping/solidping/commit/8c13f9bfbbafc7b5555bfcd814dd10274e46694a))
* **incidents:** a status page entry left open after its incident is resolved can be closed in one click, with a standard message in the page's language ([#1817](https://github.com/solidping/solidping/issues/1817)) ([11338d6](https://github.com/solidping/solidping/commit/11338d614d8783c71d407763c7b62ac8a91c5373))
* **status-pages:** a status page can have a default language, and remembers the language a visitor picks. In the API, `"language": null` now clears the setting, and a status page update from the CLI no longer clears the custom domain. Requested by [@matheusfenolio](https://github.com/matheusfenolio) ([#1793](https://github.com/solidping/solidping/issues/1793)) ([6d3dc73](https://github.com/solidping/solidping/commit/6d3dc73b88d6ef642479e6d613fa981735094943))
* **i18n:** Ukrainian is available in the dashboard, the status pages and the emails, contributed by [@matheusfenolio](https://github.com/matheusfenolio) ([#1770](https://github.com/solidping/solidping/issues/1770)) ([0b0ef8c](https://github.com/solidping/solidping/commit/0b0ef8cdb0db15de352eab8f193635a1d9a35c54))
* **auth:** `solidping admin reset-password` resets an account's password from the server, without email or a restart, following a question from [@skibbipl](https://github.com/skibbipl) ([#1795](https://github.com/solidping/solidping/issues/1795)) ([53cc8ae](https://github.com/solidping/solidping/commit/53cc8ae394f20734d58133c82ae7e846056b07d5))
* **agents:** a small device such as an ESP32 board can be added to a private location from a phone, with a setup code or its device code, and every agent now reports its device, software and version ([#1778](https://github.com/solidping/solidping/issues/1778)) ([86c6c3e](https://github.com/solidping/solidping/commit/86c6c3e5abb1b1e4d0afd122b67d9be0a47122da))
* **checks:** the "Move to group" dialog can create the group and move the selected checks into it ([#1774](https://github.com/solidping/solidping/issues/1774)) ([a542e52](https://github.com/solidping/solidping/commit/a542e5205d5570748f569c8b492c38a28d94eb7e))
* **integrations:** setting up your own Telegram bot is easier: a failed test names the real cause and the next step, and "Find my chat" lists the chats to pick from ([#1769](https://github.com/solidping/solidping/issues/1769)) ([db88631](https://github.com/solidping/solidping/commit/db8863121114fed73c7485e6ff669883296c14c3))
* **apps:** the links to the paid plans are hidden inside the SolidPing apps ([#1822](https://github.com/solidping/solidping/issues/1822)) ([4bb4cb6](https://github.com/solidping/solidping/commit/4bb4cb62861d6df0e247e99aee4e1ccc66b0630b))


### Bug Fixes

* **security:** the organization export no longer shows webhook URLs that contain a credential, nor webhook header values. Applying an export back keeps the stored values, contributed and reported by [@matheusfenolio](https://github.com/matheusfenolio) ([#1789](https://github.com/solidping/solidping/issues/1789), [#1816](https://github.com/solidping/solidping/issues/1816)) ([cf77501](https://github.com/solidping/solidping/commit/cf7750111299d36d7933434de35600b212d1bce5), [d846777](https://github.com/solidping/solidping/commit/d8467770ded22798479c7dc7c9fbd965afb60c1b))
* **security:** web push and Pushover contact secrets are encrypted at rest, existing ones included, contributed and reported by [@matheusfenolio](https://github.com/matheusfenolio) ([#1788](https://github.com/solidping/solidping/issues/1788)) ([34d22cb](https://github.com/solidping/solidping/commit/34d22cbc8f545acb03747cf97876feafcfa0fb0f))
* **security:** the sub-checks of a JavaScript check carry their organization when the server verifies that a check type is enabled, contributed and reported by [@matheusfenolio](https://github.com/matheusfenolio) ([#1790](https://github.com/solidping/solidping/issues/1790)) ([7d4f162](https://github.com/solidping/solidping/commit/7d4f1628c886dbc3c6090fc90846644f1c3fb569))
* **docker:** the image is built on `distroless/static`, without glibc, which removes CVE-2026-146838 from it and makes it smaller, contributed by [@matheusfenolio](https://github.com/matheusfenolio) ([#1781](https://github.com/solidping/solidping/issues/1781)) ([361c0e8](https://github.com/solidping/solidping/commit/361c0e8d675ce434717c84613f0986b6e11cf389))
* **incidents:** when the regions of a check that needs all of them to fail disagree, its status no longer flips between up and down: it shows a warning, and an open incident can resolve. With a confirmation period of 0, the incident now opens when the last region confirms the failure ([#1823](https://github.com/solidping/solidping/issues/1823)) ([c2a6f8d](https://github.com/solidping/solidping/commit/c2a6f8dcffdfc96dbbdd5d8b2298c842f16f225e))
* **checks:** a run that outlives its lease no longer releases the lease of the newer run, which could start the same check a third time ([#1821](https://github.com/solidping/solidping/issues/1821)) ([12bc1c3](https://github.com/solidping/solidping/commit/12bc1c385e0f9b99b6e6504dc611142628127ec5))
* **agents:** checks run by an agent no longer bunch up on the same second, which made an organization under its checks-per-minute cap lose runs ([#1767](https://github.com/solidping/solidping/issues/1767)) ([87e805b](https://github.com/solidping/solidping/commit/87e805b352ee308ba4b43a64d0699d37a6c17d86))
* **agents:** the agent's log shows when the host slept, and an unreachable server is logged once instead of at every attempt ([#1777](https://github.com/solidping/solidping/issues/1777)) ([8640e1c](https://github.com/solidping/solidping/commit/8640e1cb4b9dd6d3af6cbfccb46b20c38e107b7b))
* **status-pages:** a failed refresh no longer replaces a working status page with "not found": the last data stays, and a page that cannot load offers a Retry button, contributed by [@matheusfenolio](https://github.com/matheusfenolio) ([#1800](https://github.com/solidping/solidping/issues/1800)) ([8a4f299](https://github.com/solidping/solidping/commit/8a4f299c3cf14f8558733aac8b820c7375dfaccb))
* **status-pages:** lists and headings in status updates are rendered, and dates use the page's language and show the time zone, contributed by [@matheusfenolio](https://github.com/matheusfenolio) ([#1810](https://github.com/solidping/solidping/issues/1810)) ([acff9e0](https://github.com/solidping/solidping/commit/acff9e0bac8c95c8f776500ce3e46b2bdb98f672))
* **status-pages:** accessibility: text and table alternatives to the availability and response-time charts, section headings, live announcements of status changes, reduced motion with a pause button on TV boards, a readable page without JavaScript, and an embedded widget that shows an unknown status when it can no longer refresh, contributed by [@matheusfenolio](https://github.com/matheusfenolio) ([#1801](https://github.com/solidping/solidping/issues/1801), [#1805](https://github.com/solidping/solidping/issues/1805), [#1807](https://github.com/solidping/solidping/issues/1807), [#1808](https://github.com/solidping/solidping/issues/1808), [#1809](https://github.com/solidping/solidping/issues/1809), [#1811](https://github.com/solidping/solidping/issues/1811)) ([7083225](https://github.com/solidping/solidping/commit/70832253f562312cbd26bb325e7bb93fd7d7574e), [5c0823c](https://github.com/solidping/solidping/commit/5c0823cd7e167655748be37b42b52eb2b30c2e7c), [8506011](https://github.com/solidping/solidping/commit/85060112f75d73c3f8f24da8529a07437f70fd09), [e82df98](https://github.com/solidping/solidping/commit/e82df98c16d1bf13619eadff86744d15d10be248), [60236ce](https://github.com/solidping/solidping/commit/60236ce5b009d39abb3e2750f96d44ecf632cb7b), [cbf2e87](https://github.com/solidping/solidping/commit/cbf2e8777a24801f73181c406ab22bb833d9d5f9))
* **dashboard:** accessibility: names on every icon button and select, uptime strips usable from the keyboard, a skip link and a title for each page, form errors tied to their field, focus restored after dialogs, and better contrast in light mode, contributed by [@matheusfenolio](https://github.com/matheusfenolio) ([#1794](https://github.com/solidping/solidping/issues/1794), [#1796](https://github.com/solidping/solidping/issues/1796), [#1797](https://github.com/solidping/solidping/issues/1797), [#1799](https://github.com/solidping/solidping/issues/1799), [#1803](https://github.com/solidping/solidping/issues/1803), [#1806](https://github.com/solidping/solidping/issues/1806)) ([526ce9c](https://github.com/solidping/solidping/commit/526ce9cc386200c850e17e4277fc67440600fdb7), [121e40a](https://github.com/solidping/solidping/commit/121e40ae1383d1cb56fda279c7d164064b1cbf4b), [eada73b](https://github.com/solidping/solidping/commit/eada73b7797463dfc57719e73c5be08f00b86123), [bd681ef](https://github.com/solidping/solidping/commit/bd681ef9302e35c085e20c41afa53be5d9f65fac), [d252ada](https://github.com/solidping/solidping/commit/d252ada12b816dd7ce061f5fa1695a95091a935e), [34e07b5](https://github.com/solidping/solidping/commit/34e07b52ff7c50a6dee5e18de87bbbe7bcc25b5a))
* **dashboard:** the check, status page and maintenance forms ask before unsaved changes are lost, contributed by [@matheusfenolio](https://github.com/matheusfenolio) ([#1804](https://github.com/solidping/solidping/issues/1804)) ([6a45ad7](https://github.com/solidping/solidping/commit/6a45ad73fb43700fe77ff896c98db15ffd8f97cf))
* **dashboard:** the copy buttons work when the dashboard is opened over plain HTTP, and "Copied" only shows after a real copy, reported by [@matheusfenolio](https://github.com/matheusfenolio) ([#1785](https://github.com/solidping/solidping/issues/1785)) ([100a265](https://github.com/solidping/solidping/commit/100a265e755353b5a04ee0fda1b4b83b5fd6fc59))
* **dashboard:** the sign-up and invitation forms say why they are refused, in the user's language ([#1819](https://github.com/solidping/solidping/issues/1819)) ([fb589c5](https://github.com/solidping/solidping/commit/fb589c5b0fb7b67c0abbeb70a497fbaae3af1e34))
* **dashboard:** the response-time chart is wider on a phone, and clicking a result's dot reliably selects it ([#1812](https://github.com/solidping/solidping/issues/1812)) ([29cd6ee](https://github.com/solidping/solidping/commit/29cd6eea8a713d427dd004411efdbf92d2d84d39))
* **dashboard:** Back no longer reopens an edit form just left, and an incident whose check was deleted says so instead of showing an ID ([#1776](https://github.com/solidping/solidping/issues/1776)) ([bef73a4](https://github.com/solidping/solidping/commit/bef73a41a32bfa1a11a29b1d12a0523c57a60081))
* **import:** the UptimeRobot import says what is wrong with a file it cannot use, and refuses a file with a failed page instead of importing part of it ([#1768](https://github.com/solidping/solidping/issues/1768)) ([3f4896f](https://github.com/solidping/solidping/commit/3f4896ff0e33c0382d19fff8d458666730b0f938))
* **deps:** Go dependencies updated (non-major), `go-msgauth` to v0.7.2 and `html-to-image` to v2 ([#1783](https://github.com/solidping/solidping/issues/1783), [#1784](https://github.com/solidping/solidping/issues/1784), [#1792](https://github.com/solidping/solidping/issues/1792), [#1802](https://github.com/solidping/solidping/issues/1802)) ([b7b765d](https://github.com/solidping/solidping/commit/b7b765d7101b5928cd5b7ba7ac4da0e09ba22fb8), [9c8435a](https://github.com/solidping/solidping/commit/9c8435af5a134b18bcf7a399f9526c9acb1a34ab), [4c0b7b0](https://github.com/solidping/solidping/commit/4c0b7b02f6dbb1e6663e7fcf87b2ea25c49747b1), [20a4c4c](https://github.com/solidping/solidping/commit/20a4c4c32c14471b2a210083cb367b2e1d3e32eb))

## [0.77.0](https://github.com/solidping/solidping/compare/v0.76.0...v0.77.0) (2026-12-23)


### Features

* **security:** `SP_AUTH_JWT_SECRET` is no longer read, and a startup warning names it if it is still set: remove it. Before upgrading from a version older than v0.73.0, start v0.76.x once, otherwise everyone has to sign in again and the links already sent stop working. The Helm chart drops `auth.existingSecret` and deletes the `<release>-auth` Secret that older charts created ([#1763](https://github.com/solidping/solidping/issues/1763)) ([c530bba](https://github.com/solidping/solidping/commit/c530bbaced5508ec59caf703110835bee930e58e))
* **auth:** sign in with a username or the email address, with the same password. The username is optional and set in Account → Profile. In the Go client, `LoginRequest.Email` is now a plain `string` ([#1755](https://github.com/solidping/solidping/issues/1755)) ([a389326](https://github.com/solidping/solidping/commit/a38932688760947b1e550eafc576bd41b896773a))
* **i18n:** Japanese, Korean and Italian are available in the dashboard, the status pages and the emails, contributed and requested by [@matheusfenolio](https://github.com/matheusfenolio) ([#1747](https://github.com/solidping/solidping/issues/1747), [#1748](https://github.com/solidping/solidping/issues/1748), [#1749](https://github.com/solidping/solidping/issues/1749)) ([3c01a58](https://github.com/solidping/solidping/commit/3c01a587bb1701f115f5b71df03919770f38d940), [413150f](https://github.com/solidping/solidping/commit/413150f96ef36319e749707060f080399d787b20), [d9e0866](https://github.com/solidping/solidping/commit/d9e086605ba746123e27013338a62c2c710d3fcf))
* **checks:** the selected checks can be disabled and enabled together from the selection bar, with the option to resolve their open incidents ([#1753](https://github.com/solidping/solidping/issues/1753)) ([64ee773](https://github.com/solidping/solidping/commit/64ee773835d922efea1b386a834770d189557dca))
* **status-pages:** a status page theme can be copied, exported and imported as JSON, to reuse it on another page, organization or instance, requested by [@matheusfenolio](https://github.com/matheusfenolio) ([#1760](https://github.com/solidping/solidping/issues/1760)) ([3b22798](https://github.com/solidping/solidping/commit/3b22798680cd8297080847bfa7f3d9cf95dfea71))
* **apps:** inside a SolidPing app, the dashboard menu opens the app's own settings ([#1762](https://github.com/solidping/solidping/issues/1762)) ([9657484](https://github.com/solidping/solidping/commit/965748412948fab3ba6097b8addc351de68b1271))


### Bug Fixes

* **security:** a change of organization role, or the loss of the super admin right, applies on the next request instead of when the access token expires ([#1766](https://github.com/solidping/solidping/issues/1766)) ([805357b](https://github.com/solidping/solidping/commit/805357b7ab60ff155bfe042a2dc214759d16d653))
* **checks:** clicking a cell of the availability strip zooms the response time chart to its time window ([#1764](https://github.com/solidping/solidping/issues/1764)) ([bbcce4e](https://github.com/solidping/solidping/commit/bbcce4ec6e76e9e6f520ec81ed53aaea12a1b890))
* **i18n:** the missing Polish strings are translated, and the docs explain how to export the JSON from Pingdom ([#1752](https://github.com/solidping/solidping/issues/1752)) ([9e7b2e4](https://github.com/solidping/solidping/commit/9e7b2e4763fb21215aea49d05b83b3657ca4be8d))
* **ci:** languages missing from the Crowdin project are added before the translations are synced ([#1759](https://github.com/solidping/solidping/issues/1759)) ([2a6d468](https://github.com/solidping/solidping/commit/2a6d468b33c2e0473f82b4934035362fdfc59642))
* **deps:** Go dependencies updated (non-major) ([#1761](https://github.com/solidping/solidping/issues/1761)) ([c864ceb](https://github.com/solidping/solidping/commit/c864cebc7c92a1d3a61662a19035df10c5973287))

## [0.76.0](https://github.com/solidping/solidping/compare/v0.75.0...v0.76.0) (2026-12-22)


### Features

* **checks:** any check can invert its result, so that a met condition means down: a port that must stay closed, a host that must not be reachable, a decommissioned service that must stay off. Requested on Discord, contributed by [@matheusfenolio](https://github.com/matheusfenolio) ([#1742](https://github.com/solidping/solidping/issues/1742)) ([5e11c81](https://github.com/solidping/solidping/commit/5e11c813ca1edf0f5020d600d6258653f016c4ba))
* **i18n:** Polish is available in the dashboard, the status pages and the emails, contributed and requested by [@matheusfenolio](https://github.com/matheusfenolio) ([#1733](https://github.com/solidping/solidping/issues/1733)) ([389a238](https://github.com/solidping/solidping/commit/389a2388769e9df21afd428a6089612d62c6fc65))


### Bug Fixes

* **status:** a disabled check is shown in gray on the status page, with its last known status, instead of as a live outage. Requested on Discord ([#1736](https://github.com/solidping/solidping/issues/1736)) ([878300e](https://github.com/solidping/solidping/commit/878300e49f69f4a01591965602d2a37d44c1c876))
* **email:** a self-hosted instance no longer sends email to the seeded `admin@solidping.io` address, and the dashboard tells the admin to change it ([#1730](https://github.com/solidping/solidping/issues/1730)) ([5c2f2f6](https://github.com/solidping/solidping/commit/5c2f2f692f6c78b95afb8bea795c8e8989c6b436))
* **auth:** cancelling a single sign-on returns to the login page it started from, with the reason and the destination kept ([#1740](https://github.com/solidping/solidping/issues/1740)) ([7f7f5ed](https://github.com/solidping/solidping/commit/7f7f5edad1113c5f1d930af6c2af6d85d61f5223))
* **auth:** the legacy `SP_AUTH_JWT_SECRET` is imported only once, so it no longer becomes valid again after its key expired or was revoked. If that key was already deleted and the variable is still set, remove the variable before upgrading to avoid one last import ([#1737](https://github.com/solidping/solidping/issues/1737)) ([145d3e4](https://github.com/solidping/solidping/commit/145d3e473317bb5faa4a483ee7e2f66e80da333f))
* **discovery:** a check's suggestions open with the check's slug in the URL on PostgreSQL ([#1738](https://github.com/solidping/solidping/issues/1738)) ([b08126f](https://github.com/solidping/solidping/commit/b08126f37686da5d560ccb8c637a615a533365cc))
* **email:** emails show the organization's name next to its custom logo ([#1744](https://github.com/solidping/solidping/issues/1744)) ([e42a489](https://github.com/solidping/solidping/commit/e42a489a78c390a7625c61b367978d25ed9cad03))
* **compose:** `docker-compose.build.yml` mounts the PostgreSQL 19 data where the image expects it, so the database starts, contributed by [@ytbjpnu-spec](https://github.com/ytbjpnu-spec) ([#1735](https://github.com/solidping/solidping/issues/1735)) ([67f1c28](https://github.com/solidping/solidping/commit/67f1c28a2e3f09d66af6b73f666a20a2f0dae230))
* **logs:** normal startups and canceled requests are no longer logged as faults ([#1739](https://github.com/solidping/solidping/issues/1739)) ([e6b4d91](https://github.com/solidping/solidping/commit/e6b4d91bf64199457d8f4ae1695c685453534247))

## [0.75.0](https://github.com/solidping/solidping/compare/v0.74.0...v0.75.0) (2026-12-22)


### Features

* **checks:** monitor the game servers of a Pterodactyl or Pelican panel with a read-only client API key: the panel itself, or one server with its state, CPU, memory and disk. With discovery on, the panel check lists its servers and suggests their checks, Minecraft and Source game checks included. Requested on Discord ([#1723](https://github.com/solidping/solidping/issues/1723)) ([89b6261](https://github.com/solidping/solidping/commit/89b626149cd7c92ece3651d73a12eefff8a8b506))

## [0.74.0](https://github.com/solidping/solidping/compare/v0.73.0...v0.74.0) (2026-12-22)


### Features

* **discovery:** a Docker check can create the checks of its containers by itself, for those carrying `solidping.*` labels or for all of them, and pauses them when a container is removed. Off by default. A stopped container is no longer shown as gone from its source, and UDP ports are no longer suggested. Requested by Dolan on Discord ([#1724](https://github.com/solidping/solidping/issues/1724)) ([4c6c7a2](https://github.com/solidping/solidping/commit/4c6c7a2f8daf36613b429432b21a3cf121630ed1))
* **auth:** connect Home Assistant by approving it in the browser, with no code to compare, and choose how long an approval lasts, from 7 days to no expiration ([#1721](https://github.com/solidping/solidping/issues/1721)) ([0104e22](https://github.com/solidping/solidping/commit/0104e22569b46dc5e1058114d3a5cdb1b142bf90))
* **checks:** Kubernetes checks can run from an agent inside the cluster (`inCluster: true`, allowed on the agent with `SP_K8S_ALLOW_IN_CLUSTER=true`), so a cluster with a private API can be monitored ([#1722](https://github.com/solidping/solidping/issues/1722)) ([00cf7c1](https://github.com/solidping/solidping/commit/00cf7c1f44a3074236e7a4ceb4bbe77965e0e021))
* **import:** import your checks from Uptime.com, with an API token or pasted JSON ([#1701](https://github.com/solidping/solidping/issues/1701)) ([d0bb0f0](https://github.com/solidping/solidping/commit/d0bb0f0612d1fb90172c09d394d922ad731f1eab))
* **workers:** the new Server &gt; Workers page and `GET /api/v1/system/workers` list every worker with its version, built-in nodes included. They replace the Server &gt; Agents page and the undocumented, superadmin-only `GET /api/v1/system/agents`, which is removed ([#1703](https://github.com/solidping/solidping/issues/1703)) ([5017ece](https://github.com/solidping/solidping/commit/5017ece7aa22311b59401b85b6f7fc9f88b62319))
* **apps:** server support for the upcoming Android and iPhone apps: sign-in through the system browser, confirmed there before the app receives the session, incident details and urgency in push notifications, and a push relay for the iPhone ([#1707](https://github.com/solidping/solidping/issues/1707), [#1709](https://github.com/solidping/solidping/issues/1709), [#1710](https://github.com/solidping/solidping/issues/1710), [#1720](https://github.com/solidping/solidping/issues/1720)) ([c642790](https://github.com/solidping/solidping/commit/c6427909a7f4dac4ed6ac2d76cbaa5ad54b63f14), [0b69639](https://github.com/solidping/solidping/commit/0b696395ea8de1fb3cb20cec2d376bb21b173de3), [1df711a](https://github.com/solidping/solidping/commit/1df711adce5e3c3261c86899cf56443257110b37), [c7d4bcf](https://github.com/solidping/solidping/commit/c7d4bcfe3a0313766f7bea8e0568a948ca2c7b1a))


### Bug Fixes

* **dash:** assertion editors can combine several assertions with AND/OR, on MQTT checks for example ([#1696](https://github.com/solidping/solidping/issues/1696)) ([aeb8f2d](https://github.com/solidping/solidping/commit/aeb8f2d19f6f7c970834deb66c937e2ba712d1b6))
* **dash:** the group list scrolls in the move-to-group dialog, contributed by [@matheusfenolio](https://github.com/matheusfenolio), reported by [@skibbipl](https://github.com/skibbipl) ([#1704](https://github.com/solidping/solidping/issues/1704)) ([702275b](https://github.com/solidping/solidping/commit/702275b8d508396b223909b77d98ba106286e8e0))
* **results:** hourly, daily and monthly results keep the output their results have in common, so the error of a failed check is no longer lost ([#1712](https://github.com/solidping/solidping/issues/1712)) ([487699a](https://github.com/solidping/solidping/commit/487699aeec56b417912207fa6d825eaa66a07864))
* **agents:** an agent reconnects at once when its connection is dead, and the checks of a dozing agent (a phone, typically) are no longer reported as a platform problem ([#1711](https://github.com/solidping/solidping/issues/1711)) ([1f9e738](https://github.com/solidping/solidping/commit/1f9e73834bc1843d4a827b265797857e6be9aa88))
* **auth:** reopening the sign-in landing page while signed in goes to the dashboard instead of showing a sign-in failure ([#1713](https://github.com/solidping/solidping/issues/1713)) ([aac8ce2](https://github.com/solidping/solidping/commit/aac8ce264feb2f77e55b39a4d5b2732e7e68049e))
* **dash:** the Knowledge context shows only the properties that are set, with a button to add the others ([#1715](https://github.com/solidping/solidping/issues/1715)) ([6b44ca6](https://github.com/solidping/solidping/commit/6b44ca6d29d00a10c8465524539f97243c077f4d))
* **dash:** the title stays readable in the header of detail pages on a phone ([#1717](https://github.com/solidping/solidping/issues/1717)) ([8837490](https://github.com/solidping/solidping/commit/88374901cfe3d264d89a1354d4d8e6027d29b3b0))
* **dash:** every organization page is named in the breadcrumb ([#1714](https://github.com/solidping/solidping/issues/1714)) ([3a81dd9](https://github.com/solidping/solidping/commit/3a81dd99755e60aa4fa061e550d9b3591efb34d6))
* **dash:** the check page shows the icon of the check type next to its title ([#1716](https://github.com/solidping/solidping/issues/1716)) ([7c5f679](https://github.com/solidping/solidping/commit/7c5f67940e22c4a6da895625234f7e9077677e06))

## [0.73.0](https://github.com/solidping/solidping/compare/v0.72.0...v0.73.0) (2026-12-21)


### ⚠ BREAKING CHANGES

* **discovery:** the discovery scans are now checks that list what their target holds: a scan configured before this release becomes a listing check ([#1665](https://github.com/solidping/solidping/issues/1665)) ([3433fe7](https://github.com/solidping/solidping/commit/3433fe7666ff1832a2686d212392c860a128eca7))

### Features

* **discovery:** a check lists what its target holds, with a dashboard, and the checks promoted from it follow their source ([#1642](https://github.com/solidping/solidping/issues/1642), [#1665](https://github.com/solidping/solidping/issues/1665)) ([bd8f874](https://github.com/solidping/solidping/commit/bd8f8749fee81e9d12fb7271c102bf4498eff5c7), [3433fe7](https://github.com/solidping/solidping/commit/3433fe7666ff1832a2686d212392c860a128eca7))
* **knowledge:** ops context, runbooks and agent notes, shared by humans and AI agents ([#1358](https://github.com/solidping/solidping/issues/1358)) ([e51ede3](https://github.com/solidping/solidping/commit/e51ede337403e3e81e7f6570720f1aec39bfe684))
* **checks:** the domain check counts down to the expiry date paid at the registrar ([#1666](https://github.com/solidping/solidping/issues/1666)) ([2632413](https://github.com/solidping/solidping/commit/26324134a4b9dd9b2421ce4cdff5673a58c38e13))
* **security:** key rotation: master key rotation, data key rotation (`rotate-data-keys`), and the JWT signing keys split into session and link key rings (table renamed `signing_keys`) ([#1677](https://github.com/solidping/solidping/issues/1677), [#1680](https://github.com/solidping/solidping/issues/1680), [#1683](https://github.com/solidping/solidping/issues/1683)) ([4845086](https://github.com/solidping/solidping/commit/4845086cea5ae34cef13a04a6483d913baa517e8), [c2d8a53](https://github.com/solidping/solidping/commit/c2d8a530f9e7b3653acc053292d1a8f0d69b8329), [35b6039](https://github.com/solidping/solidping/commit/35b603990eb7d8b62b9ec0a922cf119ef861fef5))
* **scheduling:** private locations are sized from their agents ([#1673](https://github.com/solidping/solidping/issues/1673)) ([f3dc207](https://github.com/solidping/solidping/commit/f3dc20728b99f6421bd599e563d75a8954d30bed))
* **agents:** agents claim worker tasks on a server signal instead of polling ([#1662](https://github.com/solidping/solidping/issues/1662)) ([45b7962](https://github.com/solidping/solidping/commit/45b7962ad639d1e282b09474431e20fd03e65de9))


### Bug Fixes

* **security:** secrets are encrypted or hashed at rest: encryption on by default in the images and Helm chart, 2FA TOTP seeds encrypted and recovery codes hashed, `tls_storage` values encrypted with the system DEK, device codes hashed and pending device PATs sealed, presented bearer tokens and iCal secrets hashed, contributed and reported by [@matheusfenolio](https://github.com/matheusfenolio) ([#1644](https://github.com/solidping/solidping/issues/1644), [#1646](https://github.com/solidping/solidping/issues/1646), [#1647](https://github.com/solidping/solidping/issues/1647), [#1648](https://github.com/solidping/solidping/issues/1648), [#1654](https://github.com/solidping/solidping/issues/1654)) ([c3071c3](https://github.com/solidping/solidping/commit/c3071c3d909fc5d87a4a72813a3f7250576214e8), [92b3c2a](https://github.com/solidping/solidping/commit/92b3c2a3050dde98e375d0ddfb549afa835faa8f), [40614b0](https://github.com/solidping/solidping/commit/40614b082821f372efecc230501780633f9e3dd7), [f9e1826](https://github.com/solidping/solidping/commit/f9e1826d56557a30e43da35305c7b27e5f7fde69), [767b3a4](https://github.com/solidping/solidping/commit/767b3a4ef2437d1a5a09d1a9f47f52ad420f1cc2))
* **security:** less exposure: credential URLs masked in integration test results for non-admins, per-check badges require a public status-page listing, public status pages show the resource's public name, WHOIS dials go through the egress guard, contributed and reported by [@matheusfenolio](https://github.com/matheusfenolio) ([#1645](https://github.com/solidping/solidping/issues/1645), [#1651](https://github.com/solidping/solidping/issues/1651), [#1649](https://github.com/solidping/solidping/issues/1649), [#1650](https://github.com/solidping/solidping/issues/1650)) ([053ddb5](https://github.com/solidping/solidping/commit/053ddb53920b6c6ec1a2ebc094c5a14c79645c82), [553b38a](https://github.com/solidping/solidping/commit/553b38a47f3dece979273afd6b1b21ade45f22ac), [17de944](https://github.com/solidping/solidping/commit/17de9441bf2b4667b3d6014cd4de08c5b7755b50), [a6f14fb](https://github.com/solidping/solidping/commit/a6f14fb8ef87aff3e9b4bf67d4ae1d6642ca0076))
* **security:** discovery gate on template paths, passkey step-up for the 2FA mandate, escaped badge snippets, a budget on the fresh unsubscribe link mail, and PAT listing bound to its org ([#1676](https://github.com/solidping/solidping/issues/1676), [#1693](https://github.com/solidping/solidping/issues/1693)) ([8fefb34](https://github.com/solidping/solidping/commit/8fefb3414032c484b7446e5dd68555cc06291252), [46bba79](https://github.com/solidping/solidping/commit/46bba79928d9b23c40eb99de02c78b65bfbbf25c))
* **notifications:** webhook and response URLs are never logged on transport errors ([#1643](https://github.com/solidping/solidping/issues/1643)) ([688d5b4](https://github.com/solidping/solidping/commit/688d5b4241f9d5c18305c9d3c721d55e6d6084d3))
* **checks:** ICMP uses a random echo identifier per burst, so checks no longer time out under rootless Podman, reported by [@matheusfenolio](https://github.com/matheusfenolio) ([#1669](https://github.com/solidping/solidping/issues/1669)) ([14bc78d](https://github.com/solidping/solidping/commit/14bc78dbd72e5b73fc3b912cf31eaa5236baf0f1))
* **email:** an unnamed organization is named by its slug in reports and emails, reported by [@skibbipl](https://github.com/skibbipl) ([#1695](https://github.com/solidping/solidping/issues/1695)) ([bdb5f53](https://github.com/solidping/solidping/commit/bdb5f531ac2a3f9f5179e9510e10eccb4353ccd7))
* **checks:** large manifest applies get their own request budget and keep their audit event ([#1671](https://github.com/solidping/solidping/issues/1671)) ([08dfaf9](https://github.com/solidping/solidping/commit/08dfaf99ba3bdfcdc70c488c4bc48048f0e74ea2))
* **dash:** a searchable group picker in the bulk move-to-group dialog, and the dependency tree filter bar stays when no check matches ([#1659](https://github.com/solidping/solidping/issues/1659), [#1661](https://github.com/solidping/solidping/issues/1661)) ([42b7709](https://github.com/solidping/solidping/commit/42b77098817b2c517b2706ddfab3166361940c21), [5b8e204](https://github.com/solidping/solidping/commit/5b8e204c423dbc847fbbe98f9e0dd30916188b9a))
* **agents:** the agent keeps its connection when the revocation check fails transiently ([#1632](https://github.com/solidping/solidping/issues/1632)) ([d133280](https://github.com/solidping/solidping/commit/d133280daec3aa35384f8d1e2360d495d0fd9ec1))
* **tracediag:** a path trace is stored with its own timeout, not the expired trace budget ([#1656](https://github.com/solidping/solidping/issues/1656)) ([6c8594a](https://github.com/solidping/solidping/commit/6c8594ad0db36084133480f33270cffbfb53c7aa))
* **db:** results statistics and the visibility map stay fresh on Postgres ([#1670](https://github.com/solidping/solidping/issues/1670)) ([458baa7](https://github.com/solidping/solidping/commit/458baa7d937037f4ddc090477d64a8acd2c90b8a))
* quieter logs for expected cases, and a retryable 503 on database timeouts ([#1658](https://github.com/solidping/solidping/issues/1658)) ([6be414d](https://github.com/solidping/solidping/commit/6be414dc3ef6cfba9243cc4a85078e4117de18da))
* **web:** the GitHub star link points to solidping/solidping ([#1687](https://github.com/solidping/solidping/issues/1687)) ([1d0902b](https://github.com/solidping/solidping/commit/1d0902bf0f02607f298b70e9f435ede817d7bee1))
* **deps:** dependencies updated: Go modules (non-major), quic-go v0.67.0, goja, age-encryption v0.4.0 ([#1663](https://github.com/solidping/solidping/issues/1663), [#1674](https://github.com/solidping/solidping/issues/1674), [#1684](https://github.com/solidping/solidping/issues/1684), [#1686](https://github.com/solidping/solidping/issues/1686)) ([8cc6176](https://github.com/solidping/solidping/commit/8cc617636ffab0f55aeff476882a37d71cd1d74b), [43000fb](https://github.com/solidping/solidping/commit/43000fba1fb0e43847a41b638168589a823a7b8f), [1d0d63f](https://github.com/solidping/solidping/commit/1d0d63f7b9aef62310db3e1e263bfc2235ce9a0d), [9941c25](https://github.com/solidping/solidping/commit/9941c2513feb2bfce599e4c22dee70b1a92b8a58))

## [0.72.0](https://github.com/fclairamb/solidping/compare/v0.71.0...v0.72.0) (2026-12-18)


### Features

* **checks:** the recent results list shows why a check failed, contributed by [@matheusfenolio](https://github.com/matheusfenolio), requested by [@skibbipl](https://github.com/skibbipl) ([#1613](https://github.com/fclairamb/solidping/issues/1613), [#1607](https://github.com/fclairamb/solidping/issues/1607)) ([ec15dec](https://github.com/fclairamb/solidping/commit/ec15deca43b25a2d8d2d67ce0c00e351f6833114))
* **checks:** a disabled check shows as Disabled, and since when, instead of its last status ([#1628](https://github.com/fclairamb/solidping/issues/1628)) ([f63b079](https://github.com/fclairamb/solidping/commit/f63b079e84bce2419c081299485f86441994f2ee))
* **checks:** the groups rail counts All checks and Ungrouped, contributed by [@matheusfenolio](https://github.com/matheusfenolio) ([#1624](https://github.com/fclairamb/solidping/issues/1624), [#1617](https://github.com/fclairamb/solidping/issues/1617)) ([beb6f71](https://github.com/fclairamb/solidping/commit/beb6f71f358e7a4ebccd73dd05cd4a92e2ecafb2))
* **checks:** the template entry points fold into one row above the new-check form ([#1626](https://github.com/fclairamb/solidping/issues/1626)) ([42a86bb](https://github.com/fclairamb/solidping/commit/42a86bb6f64e9406eb1b99f88e1ddff2e470eaef))
* **auth:** the Firefox add-on connects in one click ([#1612](https://github.com/fclairamb/solidping/issues/1612)) ([967d442](https://github.com/fclairamb/solidping/commit/967d4420c94974028e4100ab6b3d1ef082d5958f))
* **agents:** agents claim worker tasks as soon as the server signals them, not on a timer ([#1631](https://github.com/fclairamb/solidping/issues/1631)) ([0787c3d](https://github.com/fclairamb/solidping/commit/0787c3d36f605471fb68cbdd2c07213a1cfc7094))


### Bug Fixes

* **maintenance:** uptime no longer counts downtime during a maintenance window: the cache is invalidated on window writes, on group moves and across replicas, contributed and reported by [@matheusfenolio](https://github.com/matheusfenolio) ([#1623](https://github.com/fclairamb/solidping/issues/1623), [#1629](https://github.com/fclairamb/solidping/issues/1629), [#1627](https://github.com/fclairamb/solidping/issues/1627)) ([7d19582](https://github.com/fclairamb/solidping/commit/7d19582a9dad55e2e73daccb7324bb4193a95370), [9e39cff](https://github.com/fclairamb/solidping/commit/9e39cff15ddc8bbb7b5f99ddae4a76b10b2127d0))
* **dashboard:** widgets stay in place when a filter matches no check, contributed by [@matheusfenolio](https://github.com/matheusfenolio) ([#1622](https://github.com/fclairamb/solidping/issues/1622)) ([4988d99](https://github.com/fclairamb/solidping/commit/4988d992f0b82df0d4643687343d877e198419c0))
* **deps:** Go dependencies updated ([#1609](https://github.com/fclairamb/solidping/issues/1609)) ([3de111e](https://github.com/fclairamb/solidping/commit/3de111e29050c02e7c5537cdfaa605acf6e51a16))

## [0.71.0](https://github.com/fclairamb/solidping/compare/v0.70.0...v0.71.0) (2026-12-18)


### Features

* **dash0:** the dashboard lists every check, failing first, with the filters of the checks page, requested by [@skibbipl](https://github.com/skibbipl) ([#1601](https://github.com/fclairamb/solidping/issues/1601), [#1556](https://github.com/fclairamb/solidping/issues/1556)) ([afd816d](https://github.com/fclairamb/solidping/commit/afd816d27312d5fafd983087a3abc7521d4c9a21))
* **checks:** check templates you can share by link, with an "Add to SolidPing" button, and allowed hosts for JavaScript checks, requested by [@matheusfenolio](https://github.com/matheusfenolio) ([#1596](https://github.com/fclairamb/solidping/issues/1596), [#1592](https://github.com/fclairamb/solidping/issues/1592)) ([c14df59](https://github.com/fclairamb/solidping/commit/c14df594b6c38198caecbf29a0c700eb978d531e))
* **notifications:** new WAHA channel, to send alerts through a self-hosted WhatsApp gateway, contributed by [@matheusfenolio](https://github.com/matheusfenolio) ([#1591](https://github.com/fclairamb/solidping/issues/1591)) ([4a17d06](https://github.com/fclairamb/solidping/commit/4a17d06588edae5751830d2068e52657071bcc47))
* **status-pages:** recent updates and past incidents can be hidden, contributed by [@matheusfenolio](https://github.com/matheusfenolio) ([#1594](https://github.com/fclairamb/solidping/issues/1594), [#1593](https://github.com/fclairamb/solidping/issues/1593)) ([c517421](https://github.com/fclairamb/solidping/commit/c517421025bf0134a96a5d8266ce7766a3574920))
* **checks:** the checks table shows each check's interval, contributed by [@matheusfenolio](https://github.com/matheusfenolio), requested by [@skibbipl](https://github.com/skibbipl) ([#1586](https://github.com/fclairamb/solidping/issues/1586), [#1575](https://github.com/fclairamb/solidping/issues/1575)) ([16d11e5](https://github.com/fclairamb/solidping/commit/16d11e5f6a644735bd198aa2b7007805b4c9a7d9))
* **checks:** a "disabled" status filter, and paused checks no longer count as up or down ([#1584](https://github.com/fclairamb/solidping/issues/1584)) ([2c71354](https://github.com/fclairamb/solidping/commit/2c713546161b43f3b7fcccf88b90b08b226ef81a))
* **auth:** one-click Connect for the browser extension ([#1600](https://github.com/fclairamb/solidping/issues/1600)) ([b8ad97e](https://github.com/fclairamb/solidping/commit/b8ad97e0017848d0f500879bbf9446f427128d53))
* **auth:** a forced password change right after sign-in asks only for the new password ([#1570](https://github.com/fclairamb/solidping/issues/1570)) ([45d2af3](https://github.com/fclairamb/solidping/commit/45d2af387f7d554c9c2bcb03e50a2dcacdf48b22))
* **incidents:** one Communicate block explains how a check, its incident and the status page relate ([#1574](https://github.com/fclairamb/solidping/issues/1574)) ([796d035](https://github.com/fclairamb/solidping/commit/796d035dfcd627913877b98a2bde0f6a5870e209))
* **escalation:** a schedule step shows who is on call ([#1585](https://github.com/fclairamb/solidping/issues/1585)) ([5d4806b](https://github.com/fclairamb/solidping/commit/5d4806b64041b964c02ec3d13b6710d111f2005e))
* **dash:** collapsible sidebar groups, with Alerting and Administration collapsed by default ([#1576](https://github.com/fclairamb/solidping/issues/1576)) ([279ab53](https://github.com/fclairamb/solidping/commit/279ab5339a0f3f51c97a6a2cc3bf4faf686e37e2))
* **dash0:** settings screens link to their documentation pages ([#1579](https://github.com/fclairamb/solidping/issues/1579)) ([21868ca](https://github.com/fclairamb/solidping/commit/21868ca4e6ed91b30f3c934bcd1538f576936d34))
* **dash0:** the "Star on GitHub" sidebar link goes away once clicked, or after 30 days ([#1597](https://github.com/fclairamb/solidping/issues/1597)) ([f4124b3](https://github.com/fclairamb/solidping/commit/f4124b3735b1676bfaa2f3d2c75e4ab17a80fdf9))


### Bug Fixes

* **workers:** worker registration no longer races, and is retried, so a region is not shown offline by mistake, contributed by [@matheusfenolio](https://github.com/matheusfenolio), reported by [@skibbipl](https://github.com/skibbipl) ([#1608](https://github.com/fclairamb/solidping/issues/1608), [#1582](https://github.com/fclairamb/solidping/issues/1582)) ([36c8e96](https://github.com/fclairamb/solidping/commit/36c8e96cc4a817f63011e1b12e4f2e81864b4a5a))
* **dash0:** browser-autofilled fields keep the theme's colours, contributed by [@matheusfenolio](https://github.com/matheusfenolio) ([#1568](https://github.com/fclairamb/solidping/issues/1568), [#1566](https://github.com/fclairamb/solidping/issues/1566)) ([a4b9f78](https://github.com/fclairamb/solidping/commit/a4b9f78a1d84ef019b5b2a311a191a2d4f768173))
* **security:** webhook URLs are masked below the admin role, one-time tokens are sealed in email jobs, and the two-factor enrolment page refuses a backslash `returnTo` ([#1604](https://github.com/fclairamb/solidping/issues/1604), [#1572](https://github.com/fclairamb/solidping/issues/1572)) ([2969f73](https://github.com/fclairamb/solidping/commit/2969f734035f9b5a30708ded92f2ab4c3bc208ec), [5e5ecda](https://github.com/fclairamb/solidping/commit/5e5ecda4adff6c54bf1a139652af397ea880116b))
* **agentregistry:** the agent image cache no longer fills the disk ([#1580](https://github.com/fclairamb/solidping/issues/1580)) ([cd6d019](https://github.com/fclairamb/solidping/commit/cd6d019d7e8a1a2ea7696145b36e41c418c240bd))
* **dash0:** the all-green banner counts monitored checks, not disabled ones ([#1581](https://github.com/fclairamb/solidping/issues/1581)) ([85c20fe](https://github.com/fclairamb/solidping/commit/85c20fe6b4efcb8a2a13e5e966b3d43f185979b7))
* **feedback:** a report includes only the console errors seen before its screenshot ([#1583](https://github.com/fclairamb/solidping/issues/1583)) ([e007801](https://github.com/fclairamb/solidping/commit/e0078014b19e7df3c98b357c040f289605ca450f))
* **docs:** the structural i18n checks skip stale translations ([#1571](https://github.com/fclairamb/solidping/issues/1571)) ([920d332](https://github.com/fclairamb/solidping/commit/920d332bd6edc503d8e17293b956039de532db1a))
* **deps:** Go dependencies updated, including goja and vortex-go v0.4.3 ([#1563](https://github.com/fclairamb/solidping/issues/1563), [#1595](https://github.com/fclairamb/solidping/issues/1595), [#1602](https://github.com/fclairamb/solidping/issues/1602)) ([d8e298b](https://github.com/fclairamb/solidping/commit/d8e298b4e796871aa64dff5825dcc4b953ab0ad8), [3667412](https://github.com/fclairamb/solidping/commit/36674126b145ccef2b617be295bd8f5bc9ab381e), [3668668](https://github.com/fclairamb/solidping/commit/3668668eeaa92127e000d2e23c76e1cedf13219c))

## [0.70.0](https://github.com/fclairamb/solidping/compare/v0.69.2...v0.70.0) (2026-12-16)


### Features

* **compliance:** help customers through SOC 2: monitoring coverage, org audit retention, an evidence API and a control mapping ([#1535](https://github.com/fclairamb/solidping/issues/1535)) ([ec24641](https://github.com/fclairamb/solidping/commit/ec24641dbf046bce906e798451311fbc35b36e6e))
* **audit:** stream audit events to a SIEM over a webhook, OTLP logs or syslog, per organization or server-wide ([#1531](https://github.com/fclairamb/solidping/issues/1531)) ([60df14b](https://github.com/fclairamb/solidping/commit/60df14b4db8cabd52bba2938afa26e037f749af9))
* **onboarding:** the getting-started guide opens with a single field to monitor something of your own, and stays reachable from the sidebar ([#1551](https://github.com/fclairamb/solidping/issues/1551), [#1530](https://github.com/fclairamb/solidping/issues/1530)) ([0dce1ab](https://github.com/fclairamb/solidping/commit/0dce1abf5f2e2c305040f6d8fd0713c61d8f7d67), [3f00a0f](https://github.com/fclairamb/solidping/commit/3f00a0f081e1a3671a128be9c0103878d54dec5d))
* **checks:** sample checks that cannot run on this instance no longer open incidents ([#1532](https://github.com/fclairamb/solidping/issues/1532)) ([1b9cbab](https://github.com/fclairamb/solidping/commit/1b9cbab1b6a5da6696d4325bd43432f28a9eb6e3))
* **docker:** ICMP checks work in the Docker image with no extra flag, requested by [@joel72265](https://github.com/joel72265) ([#1520](https://github.com/fclairamb/solidping/issues/1520)) ([9741f6c](https://github.com/fclairamb/solidping/commit/9741f6c82d3fbe8156127c3df37c3d11620b6489))
* **dash0:** the SLO and My alerts pages explain what they are for ([#1528](https://github.com/fclairamb/solidping/issues/1528)) ([6c8db37](https://github.com/fclairamb/solidping/commit/6c8db370fc26e53ed09304dbb568897262d50ac2))
* **i18n:** the interface is available in Russian, contributed by [@matheusfenolio](https://github.com/matheusfenolio) ([#1526](https://github.com/fclairamb/solidping/issues/1526), [#1509](https://github.com/fclairamb/solidping/issues/1509)) ([db492bd](https://github.com/fclairamb/solidping/commit/db492bd2e1282fcbe36404e5ab2c408307c3addc))
* **docs:** the documentation is published on docs.solidping.io instead of being embedded in the server ([#1492](https://github.com/fclairamb/solidping/issues/1492)) ([632e688](https://github.com/fclairamb/solidping/commit/632e688979597a3c01751a957dc6850d7d707c48))


### Bug Fixes

* **checks:** deleting a group moves its checks to "no group" instead of leaving them in a blank group, reported by [@issue-informer](https://github.com/issue-informer) ([#1521](https://github.com/fclairamb/solidping/issues/1521), [#1504](https://github.com/fclairamb/solidping/issues/1504)) ([e02daa0](https://github.com/fclairamb/solidping/commit/e02daa05811df5ef40f3a643ff93fa24ae356988))
* **checks:** stored HTTP basic auth and secret headers can be removed from the check form, reported by [@skibbipl](https://github.com/skibbipl) ([#1547](https://github.com/fclairamb/solidping/issues/1547), [#1545](https://github.com/fclairamb/solidping/issues/1545)) ([bea4cee](https://github.com/fclairamb/solidping/commit/bea4cee7938c4621129f8102bbd4980418ed4dcf))
* **dependency-tree:** the filters behave like the checks page's, and the group filter lists every group (it showed only 10), reported by [@skibbipl](https://github.com/skibbipl) ([#1559](https://github.com/fclairamb/solidping/issues/1559), [#1555](https://github.com/fclairamb/solidping/issues/1555)) ([f1dd1bd](https://github.com/fclairamb/solidping/commit/f1dd1bd92258563d05271484ee0fabae9a636741))
* **dash0:** a group can be created from a filtered checks list, and shift-click selects a range of checks ([#1496](https://github.com/fclairamb/solidping/issues/1496)) ([c340333](https://github.com/fclairamb/solidping/commit/c340333480d1b498daa2932cb9673497e65bc588))
* **checks:** the secret encryption choice is a compact signature-and-lock toggle ([#1554](https://github.com/fclairamb/solidping/issues/1554)) ([313bee4](https://github.com/fclairamb/solidping/commit/313bee4392c6d36cbef46486496a926661a3dd31))
* **checks:** domain checks on `.io` use RDAP, and a WHOIS registry connection reset is reported as an error rather than a down domain ([#1508](https://github.com/fclairamb/solidping/issues/1508)) ([0e272e6](https://github.com/fclairamb/solidping/commit/0e272e6d085b76cdaba2b764fe991a8c339616ee))
* **notifications:** the API answers 422 when Twilio refuses an SMS destination ([#1540](https://github.com/fclairamb/solidping/issues/1540)) ([467f2b2](https://github.com/fclairamb/solidping/commit/467f2b20e898a9ff6b6315c1002abdd16aeb0adb))
* **agents:** connection events identify each connection, and a lost connection logs the last time data was sent and received ([#1553](https://github.com/fclairamb/solidping/issues/1553), [#1552](https://github.com/fclairamb/solidping/issues/1552)) ([5618e92](https://github.com/fclairamb/solidping/commit/5618e92cbb12da474f3d5fbca9251366324b9d0c), [b859939](https://github.com/fclairamb/solidping/commit/b859939fcfbb963dba9c6fe277f42043818d562f))
* **server:** a node starting during a rolling update no longer runs the results aggregation twice ([#1510](https://github.com/fclairamb/solidping/issues/1510)) ([d9ff0be](https://github.com/fclairamb/solidping/commit/d9ff0beee9d0a6899e21d40d0f364a377813a5ad))
* **security:** a purged organization's stored files are deleted too ([#1537](https://github.com/fclairamb/solidping/issues/1537)) ([50a2392](https://github.com/fclairamb/solidping/commit/50a2392311bba7f02c63c380eb0cc4a4f35ae4ae))
* **watchdog:** the digest is written in plain words ([#1557](https://github.com/fclairamb/solidping/issues/1557)) ([d3ba9fc](https://github.com/fclairamb/solidping/commit/d3ba9fc52f0fa2b5cb61dfc562ae48f563af1f4c))
* **i18n:** translations are rejected when they use plural forms the language never uses ([#1549](https://github.com/fclairamb/solidping/issues/1549)) ([d6e98c3](https://github.com/fclairamb/solidping/commit/d6e98c3007948fe8991d460fab038faa91518681))
* **deps:** the advisories left in the web lockfiles are cleared and the `-chrome` image is rebuilt weekly; Go dependencies updated, including anthropic-sdk-go v2.24.0, posthog-go v2.20.0, goldmark v2.2.0, smithy-go v1.31.0 and otlp v1.12.0 ([#1499](https://github.com/fclairamb/solidping/issues/1499), [#1525](https://github.com/fclairamb/solidping/issues/1525), [#1560](https://github.com/fclairamb/solidping/issues/1560), [#1527](https://github.com/fclairamb/solidping/issues/1527), [#1550](https://github.com/fclairamb/solidping/issues/1550), [#1495](https://github.com/fclairamb/solidping/issues/1495), [#1502](https://github.com/fclairamb/solidping/issues/1502), [#1522](https://github.com/fclairamb/solidping/issues/1522), [#1544](https://github.com/fclairamb/solidping/issues/1544), [#1507](https://github.com/fclairamb/solidping/issues/1507), [#1541](https://github.com/fclairamb/solidping/issues/1541)) ([000bc9c](https://github.com/fclairamb/solidping/commit/000bc9cff848c706c336f04cec279ba651256299), [81f85e8](https://github.com/fclairamb/solidping/commit/81f85e8fce123a559beaac8fdbb5010614ee6ca0), [d79ec32](https://github.com/fclairamb/solidping/commit/d79ec320ee1dbb8884bf5d4ba7e99017e4dec6d1), [706046d](https://github.com/fclairamb/solidping/commit/706046d79ba1caa8cff3d718f2f9b2008a1f0f8b), [c1efba9](https://github.com/fclairamb/solidping/commit/c1efba9e820fe142e75b8260a6f7445fec3bbfa6), [844389a](https://github.com/fclairamb/solidping/commit/844389a92c5e10db711e4655b9922dcb863f8936), [6970e62](https://github.com/fclairamb/solidping/commit/6970e62eae62c73b5bfc2f15631df76b3771e0ef), [b4af31d](https://github.com/fclairamb/solidping/commit/b4af31dd7b4a735902d2ccc03640b6800d26f2cd), [b789557](https://github.com/fclairamb/solidping/commit/b789557861869c87ea639ff89ee26e34d4082306), [9fd8fe9](https://github.com/fclairamb/solidping/commit/9fd8fe9835e4f5631b0c253c870e3734303d242b), [7916ae3](https://github.com/fclairamb/solidping/commit/7916ae3ee7f86c53a9c5125ef5aad2e9d8abbaff))

## [0.69.2](https://github.com/fclairamb/solidping/compare/v0.69.1...v0.69.2) (2026-12-15)


### Bug Fixes

* **checks:** when an ICMP check cannot be placed, the error names the missing `icmp` capability and points to `ping_group_range` rather than `NET_RAW`, reported by [@joel72265](https://github.com/joel72265) ([#1473](https://github.com/fclairamb/solidping/issues/1473), [#1493](https://github.com/fclairamb/solidping/issues/1493)) ([58cc800](https://github.com/fclairamb/solidping/commit/58cc800b649ce8e16cd14c3e32ff4d028ad72c6c), [a5fa7c6](https://github.com/fclairamb/solidping/commit/a5fa7c6c593e1986b5d3c68de0960ec6f21e7df5))
* **i18n:** the status page is available in Portuguese, and the remaining English labels are localized, contributed by [@matheusfenolio](https://github.com/matheusfenolio) ([#1478](https://github.com/fclairamb/solidping/issues/1478)) ([6c3613e](https://github.com/fclairamb/solidping/commit/6c3613e688d8b8877de710ebc48676617cd47787))
* **regions:** default regions and the cloud region list are managed from the dashboard ([#1486](https://github.com/fclairamb/solidping/issues/1486)) ([5a2239e](https://github.com/fclairamb/solidping/commit/5a2239e6a6e626ae56c626cb17826d469ba13b56))
* **agents:** the agent image is cached only when an agent uses it, and the logs say so when `/data/files` is not writable, reported by [@skibbipl](https://github.com/skibbipl) ([#1485](https://github.com/fclairamb/solidping/issues/1485)) ([310a019](https://github.com/fclairamb/solidping/commit/310a01918be7436d98234a7e2ca9658aaa4ac37c))
* **deps:** evidence pack post-mortems render with goldmark v2; Go dependencies updated, including anthropic-sdk-go v2.22.0 and klauspost/compress v1.21.0 ([#1472](https://github.com/fclairamb/solidping/issues/1472), [#1463](https://github.com/fclairamb/solidping/issues/1463), [#1488](https://github.com/fclairamb/solidping/issues/1488), [#1490](https://github.com/fclairamb/solidping/issues/1490), [#1480](https://github.com/fclairamb/solidping/issues/1480)) ([fd4b85b](https://github.com/fclairamb/solidping/commit/fd4b85bace74e9bc9f90b37a8dce5cfabef90e9e), [b8270f3](https://github.com/fclairamb/solidping/commit/b8270f389109a49aa61e6084021113cc6efb72d8), [95eb15b](https://github.com/fclairamb/solidping/commit/95eb15bb7d46823072d667b9b503e71d8a4561b7), [be1d5f1](https://github.com/fclairamb/solidping/commit/be1d5f1975a65c002540b31cd924da99144ef791), [f41794a](https://github.com/fclairamb/solidping/commit/f41794a378e332afaa5837592cb051fa3ce278e7))

## [0.69.1](https://github.com/fclairamb/solidping/compare/v0.69.0...v0.69.1) (2026-12-14)


### Bug Fixes

* **dash0:** after a bulk "Move to group", "Set period" or "Set regions", the checks list clears its selection. The moved checks used to stay ticked, out of sight in their new group, so the next bulk move took them along ([#1469](https://github.com/fclairamb/solidping/issues/1469)) ([72e3213](https://github.com/fclairamb/solidping/commit/72e321321501592032f073ed8930cbd3c1af2881))
* **agents:** a result that arrives after its job was handed to another runner (a slow or sleeping device, such as a phone held back by Android) is no longer reported as an `INTERNAL_ERROR`. The result is still recorded, the server answers `CONFLICT`, and the agent logs it as INFO instead of ERROR ([#1468](https://github.com/fclairamb/solidping/issues/1468)) ([ca70f29](https://github.com/fclairamb/solidping/commit/ca70f29d7747eb8d8770ed39770c56cd20b72cf2))
* **checks:** creating or updating a check with a malformed `period` or `regionSpread` answers 400 `VALIDATION_ERROR` naming the field, instead of 500 `INTERNAL_ERROR` ([#1453](https://github.com/fclairamb/solidping/issues/1453)) ([6e6e7ec](https://github.com/fclairamb/solidping/commit/6e6e7ecb29e593ff8005be21250ae7c2cbc41159))
* **security:** the findings of the first nightly Trivy and CodeQL scan are fixed, mostly by updating web dependencies of the dashboard, the status pages and the docs ([#1464](https://github.com/fclairamb/solidping/issues/1464)) ([28a9f40](https://github.com/fclairamb/solidping/commit/28a9f40ecdf526b74ac3e8ba339fe75d4665b87d))
* **deps:** goldmark, the Markdown renderer of the evidence pack, moves to v2 (it no longer allows SVG in `data:image` URLs) ([#1456](https://github.com/fclairamb/solidping/issues/1456), [#1460](https://github.com/fclairamb/solidping/issues/1460)) ([270da56](https://github.com/fclairamb/solidping/commit/270da5659f79958a4fe66dea6806ba40df5dd6fb), [2d364e7](https://github.com/fclairamb/solidping/commit/2d364e741a5bc27d52c723807f35440325d8f7a1))

## [0.69.0](https://github.com/fclairamb/solidping/compare/v0.68.0...v0.69.0) (2026-12-14)


### Features

* **dash0:** webmail-style checks console: split detail page, group rail and split view ([#1420](https://github.com/fclairamb/solidping/issues/1420)) ([551da83](https://github.com/fclairamb/solidping/commit/551da83ac7417b3decafaf6dc53d376c7d5713e7))
* **i18n:** Portuguese (Brazil and Portugal) ([#1449](https://github.com/fclairamb/solidping/issues/1449)) ([3dd97b4](https://github.com/fclairamb/solidping/commit/3dd97b4e5641d8a9c42989d41ad50637e45bc741))
* **checks:** MQTT checks take their broker from an integration, listening checks alert on silent topics, and `outputPaths` keeps only the chosen values of a message ([#1425](https://github.com/fclairamb/solidping/issues/1425), [#1415](https://github.com/fclairamb/solidping/issues/1415)) ([293db9f](https://github.com/fclairamb/solidping/commit/293db9fa0d784b56cdf87ad7ad67bac1aa08b53c), [fdda2db](https://github.com/fclairamb/solidping/commit/fdda2db26865111c612e22650802223cd31008be))
* **notifications:** MQTT channel for Home Assistant, Node-RED and n8n ([#1407](https://github.com/fclairamb/solidping/issues/1407)) ([9539e1f](https://github.com/fclairamb/solidping/commit/9539e1f615323370b9ad3576b2a1acd05ca2da29))
* **auth:** org-wide 2FA requirement and an access review report ([#1437](https://github.com/fclairamb/solidping/issues/1437)) ([46e1a32](https://github.com/fclairamb/solidping/commit/46e1a32409f2d1acc548a96c8b417cdb7afead6f))
* **compliance:** audit log export as CSV and NDJSON, and an evidence pack per period for audits ([#1442](https://github.com/fclairamb/solidping/issues/1442), [#1443](https://github.com/fclairamb/solidping/issues/1443)) ([0fc0a23](https://github.com/fclairamb/solidping/commit/0fc0a2359439dd655966a7d223e890cca797f76e), [24f724b](https://github.com/fclairamb/solidping/commit/24f724b6de10418b458184908ef8c770f7be1b6c))
* **config:** runtime allow/deny policy for check types and integrations, requested by [@matheusfenolio](https://github.com/matheusfenolio) ([#1411](https://github.com/fclairamb/solidping/issues/1411)) ([883bbce](https://github.com/fclairamb/solidping/commit/883bbce0e5457b4d4ca8eb34729f6360f8c876ed))
* **startup:** `SP_SAMPLE_CHECKS=false` starts without the sample checks, requested by [@matheusfenolio](https://github.com/matheusfenolio) ([#1424](https://github.com/fclairamb/solidping/issues/1424)) ([88056ff](https://github.com/fclairamb/solidping/commit/88056ff475247664f135ecca5dad3a8f464d14b4))
* **dependency-tree:** Mermaid export, and fewer crossing lines with a hop where two cross ([#1381](https://github.com/fclairamb/solidping/issues/1381), [#1385](https://github.com/fclairamb/solidping/issues/1385)) ([4c50e1e](https://github.com/fclairamb/solidping/commit/4c50e1efd4620024913083d61141551789890d93), [96203af](https://github.com/fclairamb/solidping/commit/96203affe090790a4f8b322968a086143280bbc8))
* **status-pages:** configurable refresh interval ([#1379](https://github.com/fclairamb/solidping/issues/1379)) ([ada373e](https://github.com/fclairamb/solidping/commit/ada373e8d37387da0030d63bb088769e4692c38f))
* **deploy:** FreeBSD builds with an rc.d service, DigitalOcean one-click deploys, and `solidping.io/install.sh` redirects to the installer; the postgres-embedded mode is dropped ([#1416](https://github.com/fclairamb/solidping/issues/1416), [#1446](https://github.com/fclairamb/solidping/issues/1446), [#1393](https://github.com/fclairamb/solidping/issues/1393)) ([20e1a6e](https://github.com/fclairamb/solidping/commit/20e1a6e6cded1f28893c8e7076468c50c940cfcc), [a18f1b3](https://github.com/fclairamb/solidping/commit/a18f1b3860f99dc8b647f74a8103715cd95e356f), [e659256](https://github.com/fclairamb/solidping/commit/e659256175ca737cb965899b3aa709466bbf443a))
* **agents:** the agent image is cached in the file storage, so agents install while ghcr.io is down ([#1392](https://github.com/fclairamb/solidping/issues/1392)) ([771f3cf](https://github.com/fclairamb/solidping/commit/771f3cf2ba0ffd02b78a74f7380b3958e9368c93))


### Bug Fixes

* **status-pages:** a page saved to the iPhone home screen reopens, reported by [@matheusfenolio](https://github.com/matheusfenolio) ([#1419](https://github.com/fclairamb/solidping/issues/1419)) ([69b6a6a](https://github.com/fclairamb/solidping/commit/69b6a6a3635a89dbe3a1e982330a2671de71cb3d))
* **dash0:** a new sleep check saves without editing its duration, reported by [@matheusfenolio](https://github.com/matheusfenolio) ([#1406](https://github.com/fclairamb/solidping/issues/1406)) ([f76332d](https://github.com/fclairamb/solidping/commit/f76332db916536feda9444aee43d58b5215de913))
* **dash:** the deep link and the organization survive a password reset ([#1388](https://github.com/fclairamb/solidping/issues/1388)) ([b90af8b](https://github.com/fclairamb/solidping/commit/b90af8bdbf3dbb777e77aada132e8e449091f699))
* **dependency-tree:** hard and soft edges stay on separate lines ([#1380](https://github.com/fclairamb/solidping/issues/1380)) ([cd4e1e5](https://github.com/fclairamb/solidping/commit/cd4e1e5c41220d99db58bcd9ff53d79f7661bb88))
* **scheduling:** the fast-check reserve no longer makes the capacity page cry wolf; canceled transactions, Postgres listener recovery, capacity advice and dependency tree links fixed ([#1438](https://github.com/fclairamb/solidping/issues/1438), [#1429](https://github.com/fclairamb/solidping/issues/1429)) ([5138967](https://github.com/fclairamb/solidping/commit/5138967681023380f9601a5dfca5a92cd921a41b), [77a5da9](https://github.com/fclairamb/solidping/commit/77a5da9aa37e590745f691e0bfce8cc0fbd43d6f))
* **watchdog:** a sleeping agent no longer raises `stale-checks:unexplained` ([#1418](https://github.com/fclairamb/solidping/issues/1418)) ([b0898b1](https://github.com/fclairamb/solidping/commit/b0898b1bbc48d500780b09d98c90dc76c5ec611a))
* **agents:** a late agent result logs one line naming the agent and how late it was, and the image registry retries ghcr.io once on a network error ([#1386](https://github.com/fclairamb/solidping/issues/1386), [#1387](https://github.com/fclairamb/solidping/issues/1387)) ([9e529dc](https://github.com/fclairamb/solidping/commit/9e529dcd6d6056368be4abbdb9f20c8489b40b9e), [a920061](https://github.com/fclairamb/solidping/commit/a920061ae4afdedf745d63a37359667527ff69d6))
* **feedback:** a native app's bug report screenshot is linked to the server ([#1391](https://github.com/fclairamb/solidping/issues/1391)) ([ad32551](https://github.com/fclairamb/solidping/commit/ad32551e1e096cba33cfe77ef0a3fd89bcd91218))
* **security:** connection references are scoped to the check's organization; admin-only channel writes, secret headers on import, PAT lifetime cap and no account export with a PAT; MQTT incoming packets and output values capped; agent image caching throttled; clearer OAuth consent and authenticated confidential refresh ([#1450](https://github.com/fclairamb/solidping/issues/1450), [#1389](https://github.com/fclairamb/solidping/issues/1389), [#1390](https://github.com/fclairamb/solidping/issues/1390), [#1428](https://github.com/fclairamb/solidping/issues/1428)) ([2816bb3](https://github.com/fclairamb/solidping/commit/2816bb3c6309381d6ccc437681f9ba9ee2643bf3), [f3409f9](https://github.com/fclairamb/solidping/commit/f3409f9dbc9b65e02e2d8191aaea1e004c17d46a), [8fdda86](https://github.com/fclairamb/solidping/commit/8fdda86d8cccad61f9855205419cd79b51826844), [cc48c57](https://github.com/fclairamb/solidping/commit/cc48c5718939b208f5812e1a96518837dc0dbd5d))
* **deps:** Go dependency updates: goja, go-sqlite3 v1.14.54, urfave/cli v3.15.2, xdg-go/scram v1.4.1 and other non-major bumps ([#1452](https://github.com/fclairamb/solidping/issues/1452), [#1398](https://github.com/fclairamb/solidping/issues/1398), [#1441](https://github.com/fclairamb/solidping/issues/1441), [#1383](https://github.com/fclairamb/solidping/issues/1383), [#1455](https://github.com/fclairamb/solidping/issues/1455), [#1408](https://github.com/fclairamb/solidping/issues/1408)) ([f26990b](https://github.com/fclairamb/solidping/commit/f26990b7bb4ab265fdacbb9131ea7b142d807e70), [478ec44](https://github.com/fclairamb/solidping/commit/478ec4480ec2d0ec0f088b3e66c81eaa23fa2873), [a8a3bee](https://github.com/fclairamb/solidping/commit/a8a3bee4f63590155cbafe67b208450dcba266bc), [c5381f9](https://github.com/fclairamb/solidping/commit/c5381f9c416479bcdc9e7110b23f299e1282da98), [3020eb8](https://github.com/fclairamb/solidping/commit/3020eb8ee39a1534c98e49d0e7bd644396fdd8cb), [6642678](https://github.com/fclairamb/solidping/commit/6642678d0320cdbb1dc4191695cdff4b15cf36b7))

## [0.68.0](https://github.com/fclairamb/solidping/compare/v0.67.1...v0.68.0) (2026-12-12)


### Features

* **gdpr:** analytics consent, account deletion and data export for users, and full purge of an organization ([#1359](https://github.com/fclairamb/solidping/issues/1359)) ([f5aa1ea](https://github.com/fclairamb/solidping/commit/f5aa1eab855f9c31ecff476b7e71fb93c4997f62))
* **cli:** export your checks as a Gatus config, with a guide to leaving SolidPing, requested by [@TechnologyClassroom](https://github.com/TechnologyClassroom) ([#1351](https://github.com/fclairamb/solidping/issues/1351), [#1361](https://github.com/fclairamb/solidping/issues/1361)) ([cd4e497](https://github.com/fclairamb/solidping/commit/cd4e49735261dc234689a89b194ccc349527ef3a), [e9005e2](https://github.com/fclairamb/solidping/commit/e9005e2af0bf4040ce9f65b17fef4173fec3669b))
* **checks:** MQTT checks can subscribe and read device messages, for 3D printers ([#1357](https://github.com/fclairamb/solidping/issues/1357)) ([531fc93](https://github.com/fclairamb/solidping/commit/531fc93baa2064bb3a2c2786a1f8766588b97c61))
* **scheduling:** the dashboard shows worker capacity per region ([#1365](https://github.com/fclairamb/solidping/issues/1365)) ([eb0d025](https://github.com/fclairamb/solidping/commit/eb0d025f0e114d774d5e17c6772e046a954705d9))
* **dash0:** section tabs become a picker on phones ([#1367](https://github.com/fclairamb/solidping/issues/1367)) ([2701397](https://github.com/fclairamb/solidping/commit/2701397fe8b47f2c7710824812b28042b779e746))
* **agents:** an agent can set its idle window on the websocket, and its liveness follows it ([#1355](https://github.com/fclairamb/solidping/issues/1355)) ([4089a51](https://github.com/fclairamb/solidping/commit/4089a5122a62d470fe1337cc9142966054667476))


### Bug Fixes

* **encryption:** first boot on an empty Postgres no longer fails with `relation "parameters" does not exist` when the key is generated, reported by [@skibbipl](https://github.com/skibbipl) ([#1376](https://github.com/fclairamb/solidping/issues/1376)) ([9237456](https://github.com/fclairamb/solidping/commit/923745681cd3ce1c94da2b1bdfa686730689c459))
* **workers:** the workers a recreated container leaves behind are removed ([#1354](https://github.com/fclairamb/solidping/issues/1354)) ([83ba6d5](https://github.com/fclairamb/solidping/commit/83ba6d5243fcdcca0fc946dbf51193d06fb2759f))
* **security:** line breaks in Gatus export comments are neutralised, and the kiosk token is redacted ([#1361](https://github.com/fclairamb/solidping/issues/1361)) ([e9005e2](https://github.com/fclairamb/solidping/commit/e9005e2af0bf4040ce9f65b17fef4173fec3669b))
* **ci:** Go 1.27.5 for the nightly govulncheck, and a time-bound checkjs test is skipped under `-race` ([#1360](https://github.com/fclairamb/solidping/issues/1360)) ([0018b14](https://github.com/fclairamb/solidping/commit/0018b14f83b589f833618bfe6b98caf006f2ba32))
* **deps:** Go dependency updates, including grpc v1.86.0, golang-ical v0.4.0, posthog-go v2.17.1 and goja ([#1347](https://github.com/fclairamb/solidping/issues/1347), [#1352](https://github.com/fclairamb/solidping/issues/1352), [#1356](https://github.com/fclairamb/solidping/issues/1356), [#1362](https://github.com/fclairamb/solidping/issues/1362), [#1366](https://github.com/fclairamb/solidping/issues/1366), [#1372](https://github.com/fclairamb/solidping/issues/1372), [#1373](https://github.com/fclairamb/solidping/issues/1373), [#1378](https://github.com/fclairamb/solidping/issues/1378)) ([b641f53](https://github.com/fclairamb/solidping/commit/b641f538cf71e6d8e6fb37aa5bb6b62b34e5cf15), [7fe0ded](https://github.com/fclairamb/solidping/commit/7fe0ded72aa6c2b668285a7f8b1f143b842cc2ec), [b0678ef](https://github.com/fclairamb/solidping/commit/b0678ef52b410415de20150c6d4f2f96d0037b3f), [1610207](https://github.com/fclairamb/solidping/commit/16102071034c227890bb42d6201ef045b33ce452), [08fbd8e](https://github.com/fclairamb/solidping/commit/08fbd8e07cb3ca38d7396465e13ad220e377477a), [2103cf2](https://github.com/fclairamb/solidping/commit/2103cf23bffaa9ad68f64f772d770ea4d3c2753b), [2c59ba9](https://github.com/fclairamb/solidping/commit/2c59ba9df3a406c4a392716df6dc63400479d609), [b19d060](https://github.com/fclairamb/solidping/commit/b19d060c33cc07612aa83de54156419d84ee7c2e))

## [0.67.1](https://github.com/fclairamb/solidping/compare/v0.67.0...v0.67.1) (2026-12-10)


### Bug Fixes

* **availability:** badges and the uptime report email no longer count planned maintenance as downtime, like the dashboard: a maintenance day shows in blue and its failed probes are left out of the percentage. Turning off **Exclude planned maintenance** in the organization settings brings back the raw numbers ([#1342](https://github.com/fclairamb/solidping/issues/1342)) ([37436e1](https://github.com/fclairamb/solidping/commit/37436e15988fb1a3ec7bef7bd855cc7a03e3ea10))
* **deps:** Go dependency updates, including the AWS SDK, anthropic-sdk-go v2.20.0, goja, posthog-go and golang.org/x ([#1344](https://github.com/fclairamb/solidping/issues/1344)) ([06d6f0d](https://github.com/fclairamb/solidping/commit/06d6f0d73f01483fe08d5b0106b59329c490cd21))

## [0.67.0](https://github.com/fclairamb/solidping/compare/v0.66.0...v0.67.0) (2026-12-10)


### Features

* **availability:** planned maintenance no longer counts as downtime, on public status pages and on the dashboard, requested by [@dani](https://github.com/dani) ([#1317](https://github.com/fclairamb/solidping/issues/1317), [#1331](https://github.com/fclairamb/solidping/issues/1331)) ([2bf3534](https://github.com/fclairamb/solidping/commit/2bf353453690548738cc4e4d65303e4a7b331b39), [1d222f3](https://github.com/fclairamb/solidping/commit/1d222f35f3c14ff6bde975fdf708a6232a066114))
* **dash:** check group selectors show the group tree, requested by [@dani](https://github.com/dani) ([#1327](https://github.com/fclairamb/solidping/issues/1327)) ([806b320](https://github.com/fclairamb/solidping/commit/806b320005565c6bca61cf9b408c20456841ea47))
* **entitlements:** the Free plan includes one status page on a custom domain ([#1343](https://github.com/fclairamb/solidping/issues/1343)) ([b1471cd](https://github.com/fclairamb/solidping/commit/b1471cd883378ca4c9fad8c2e61ce0b8ec517b5f))
* **agents:** agents report the host's system info (OS, architecture, kernel), shown on the agent page ([#1325](https://github.com/fclairamb/solidping/issues/1325)) ([f21151a](https://github.com/fclairamb/solidping/commit/f21151a0c109407dfbcd25f3ae54b87638dd7492))
* **dash0:** the Type and Group filters of the checks list are searchable ([#1336](https://github.com/fclairamb/solidping/issues/1336)) ([ff0de61](https://github.com/fclairamb/solidping/commit/ff0de61aef8848fef7fe5d3f0620c103ef9b2e0c))
* **dependency-tree:** focus the tree on a node from the node itself ([#1328](https://github.com/fclairamb/solidping/issues/1328)) ([11f437e](https://github.com/fclairamb/solidping/commit/11f437e631a4e870e82acafa8fefe8cc92a3a29d))


### Bug Fixes

* **dash0:** opening an organization you can't access says so, instead of "not found", and offers to request access ([#1338](https://github.com/fclairamb/solidping/issues/1338)) ([e6c53e6](https://github.com/fclairamb/solidping/commit/e6c53e6814d5b3ae4afeefefd15f4af129895f36))
* **dependency-tree:** the current focus is shown and can be cleared, zoom stays readable and expand/collapse works ([#1324](https://github.com/fclairamb/solidping/issues/1324), [#1339](https://github.com/fclairamb/solidping/issues/1339)) ([af3328b](https://github.com/fclairamb/solidping/commit/af3328b389215533d56f8358891034ead10a2755), [a0d32b2](https://github.com/fclairamb/solidping/commit/a0d32b29a42b70b7f53022c949f820be762cf8fe))
* **dash:** a check result's output is rendered with the same cards as the check page ([#1323](https://github.com/fclairamb/solidping/issues/1323)) ([6219f57](https://github.com/fclairamb/solidping/commit/6219f5745ae8feae57e19d58a455877ca479eef4))
* **checks:** Esc clears the selection before the filters ([#1340](https://github.com/fclairamb/solidping/issues/1340)) ([17b12e9](https://github.com/fclairamb/solidping/commit/17b12e980872afeda6c0a5ab4184c82e15c610aa))
* **dash0:** the "how did you hear about SolidPing" prompt never sends the install's URL ([#1332](https://github.com/fclairamb/solidping/issues/1332)) ([95d6fd5](https://github.com/fclairamb/solidping/commit/95d6fd5a25d59170b8036bbd8f2614bbf24433c6))
* **deps:** Go dependency updates, including k8s.io v0.37.4 and grpc v1.85.1, and docusaurus-plugin-llms ^0.7.0 ([#1321](https://github.com/fclairamb/solidping/issues/1321), [#1329](https://github.com/fclairamb/solidping/issues/1329), [#1337](https://github.com/fclairamb/solidping/issues/1337)) ([32760ed](https://github.com/fclairamb/solidping/commit/32760edd5f60f998403e8fe18ed5b6bdfcb0590f), [a97413a](https://github.com/fclairamb/solidping/commit/a97413afe2b2dd618f6316c585052723aef15899), [b460f34](https://github.com/fclairamb/solidping/commit/b460f34a8fa3781ea86f97b9daae20a609f23bdb))

## [0.66.0](https://github.com/fclairamb/solidping/compare/v0.65.0...v0.66.0) (2026-12-08)


### Features

* **incidents:** declare one incident covering several checks or check groups ([#1279](https://github.com/fclairamb/solidping/issues/1279)) ([0a19788](https://github.com/fclairamb/solidping/commit/0a1978858b2822a5d72371c7a7866153106f4410))
* **check-groups:** check groups can nest, up to three levels (e.g. Platform > Payments > Card API), requested by [@matheusfenolio](https://github.com/matheusfenolio) ([#1301](https://github.com/fclairamb/solidping/issues/1301)) ([92b134a](https://github.com/fclairamb/solidping/commit/92b134a4f2743871b465efbb404a43afc0ad2463))
* **teams:** teams of organization members, with a view or edit right on check groups and their sub-groups, requested by [@matheusfenolio](https://github.com/matheusfenolio) ([#1305](https://github.com/fclairamb/solidping/issues/1305)) ([4c6efe7](https://github.com/fclairamb/solidping/commit/4c6efe7dd4abc58294a30324b200dea7a2585a72))
* **dependencies:** a dependency tree page with a live health overlay, contributed by [@matheusfenolio](https://github.com/matheusfenolio) ([#1285](https://github.com/fclairamb/solidping/issues/1285)) ([5947eb8](https://github.com/fclairamb/solidping/commit/5947eb8bd00b8681374302c6fa9457c290d38708))
* **notifications:** a Telegram channel with your own bot, with reply threads and optional context, contributed by [@matheusfenolio](https://github.com/matheusfenolio) ([#1292](https://github.com/fclairamb/solidping/issues/1292)) ([a7c9837](https://github.com/fclairamb/solidping/commit/a7c98375878663228785d9d5d2310bc9869f861f))
* **status-pages:** a component can aggregate the status of several checks, picked by label or by hand, requested by [@dani](https://github.com/dani) ([#1276](https://github.com/fclairamb/solidping/issues/1276)) ([ab83b1d](https://github.com/fclairamb/solidping/commit/ab83b1dca38ee5e7cc3c53313b65b522f3f5e493))
* **status-pages:** status pages show a server-rendered snapshot when JavaScript is off, requested by [@TechnologyClassroom](https://github.com/TechnologyClassroom) ([#1297](https://github.com/fclairamb/solidping/issues/1297)) ([30859d8](https://github.com/fclairamb/solidping/commit/30859d83fbb192c7f881904749336f5374670934))
* **checks:** HTTP checks can reuse their connection between probes (opt-in keep-alive), requested by [@Njoro410](https://github.com/Njoro410) ([#1293](https://github.com/fclairamb/solidping/issues/1293)) ([80636b1](https://github.com/fclairamb/solidping/commit/80636b131207b845caf8c70c904bbdf1b2a6951d))
* **checks:** SSL checks can require a post-quantum key exchange and set certificate requirements ([#1300](https://github.com/fclairamb/solidping/issues/1300)) ([4766f9f](https://github.com/fclairamb/solidping/commit/4766f9fef8833b9c7f61dd60eda1327db13f04c8))
* **scheduling:** a daily review spreads crowded check schedules and sizes the workers ([#1299](https://github.com/fclairamb/solidping/issues/1299)) ([775d2ff](https://github.com/fclairamb/solidping/commit/775d2ffa2c0e83ee87f06354b08167cc3a9095cd))
* **dash0:** the dashboard asks once how you heard about SolidPing ([#1304](https://github.com/fclairamb/solidping/issues/1304)) ([2c9db06](https://github.com/fclairamb/solidping/commit/2c9db066e4eb1071b31f994f8ff9f29954115b1d))


### Bug Fixes

* **sqlite:** an unwritable data directory is explained at startup instead of a bare "failed to create server", reported by [@joel72265](https://github.com/joel72265) ([#1308](https://github.com/fclairamb/solidping/issues/1308)) ([499d33e](https://github.com/fclairamb/solidping/commit/499d33e39b75b14ed46ab9e4cdff8b5acfb4e575))
* **status0:** status pages show their custom favicon instead of the default one, reported by [@Dmistass](https://github.com/Dmistass) ([#1275](https://github.com/fclairamb/solidping/issues/1275)) ([9c8d931](https://github.com/fclairamb/solidping/commit/9c8d9313b5602f96c365f9362675de0ec3dbe326))
* **docker:** the `-chrome` image ships the CA bundle, so its HTTPS checks verify certificates ([#1312](https://github.com/fclairamb/solidping/issues/1312)) ([e2458da](https://github.com/fclairamb/solidping/commit/e2458da5a91b848e7dc15ddaaf4df872e35e47db))
* **checkgroups:** a short group name no longer yields a slug the database rejects (500) ([#1283](https://github.com/fclairamb/solidping/issues/1283)) ([81c9d5d](https://github.com/fclairamb/solidping/commit/81c9d5d15a84941b177cc1886f4481b13960b9e7))
* **dash:** clicking the active group's name clears the group filter ([#1310](https://github.com/fclairamb/solidping/issues/1310)) ([ad8d221](https://github.com/fclairamb/solidping/commit/ad8d221a8c22885011b6f6c79ea4c2d236a1fdac))
* **healthcheck:** the health probe runs on its own transport ([#1295](https://github.com/fclairamb/solidping/issues/1295)) ([b4f0656](https://github.com/fclairamb/solidping/commit/b4f0656817953b2004b9c8c411b9894ec66997b4))
* **results:** only the archive files the rollups declare are read ([#1281](https://github.com/fclairamb/solidping/issues/1281)) ([8fceab7](https://github.com/fclairamb/solidping/commit/8fceab7e199381ae7dc121bd26bbfee115447ce1))
* **auth:** the plaintext credentials warning is hidden in test mode ([#1286](https://github.com/fclairamb/solidping/issues/1286)) ([457ad1e](https://github.com/fclairamb/solidping/commit/457ad1e7c2134dc0cfc170e4841a573c85f43cdc))
* **deps:** Go dependency updates, including anthropic-sdk-go v2, posthog-go v2.15.0 and coder/websocket v1.8.16 ([#1278](https://github.com/fclairamb/solidping/issues/1278), [#1287](https://github.com/fclairamb/solidping/issues/1287), [#1288](https://github.com/fclairamb/solidping/issues/1288), [#1289](https://github.com/fclairamb/solidping/issues/1289), [#1294](https://github.com/fclairamb/solidping/issues/1294)) ([e29f00c](https://github.com/fclairamb/solidping/commit/e29f00cb5de6a23583ca891159a397fc32339408), [16003fa](https://github.com/fclairamb/solidping/commit/16003fa7abc68c9accd898cf0fe12d62912c99a4), [176f73a](https://github.com/fclairamb/solidping/commit/176f73a5bb8902ae7db35de71f151064c3b0825f), [8095d81](https://github.com/fclairamb/solidping/commit/8095d812f1130e965a070061cc615d18c665440e), [03e5b3c](https://github.com/fclairamb/solidping/commit/03e5b3c9a9ec63684b5f6cac6081a15a010d2899))

## [0.65.0](https://github.com/fclairamb/solidping/compare/v0.64.0...v0.65.0) (2026-12-06)


### Features

* **docker:** browser checks work out of the box with the new `-chrome` image, which ships Chrome headless-shell next to the server; it follows only the stable headless-shell tag and is smoke-tested on every PR ([#1256](https://github.com/fclairamb/solidping/issues/1256), [#1261](https://github.com/fclairamb/solidping/issues/1261), [#1267](https://github.com/fclairamb/solidping/issues/1267)) ([a850370](https://github.com/fclairamb/solidping/commit/a850370000c3d362f303bf1fc2fe1b1082f635fb), [41b151f](https://github.com/fclairamb/solidping/commit/41b151f50367a985f2ce82ca8fed4314fc89d65b), [abb9188](https://github.com/fclairamb/solidping/commit/abb9188421b64e95125b13d9a62afbd03424e021))
* **incidents:** declare an incident from the dashboard, and the confirmation period can now go up to 30 days, so a check can effectively stop opening incidents on its own, requested by [@Dmistass](https://github.com/Dmistass) ([#1264](https://github.com/fclairamb/solidping/issues/1264)) ([36c4557](https://github.com/fclairamb/solidping/commit/36c455770b26bef4e1355d40b919fad478143d16))
* **status-pages:** hide the email subscription widget with `settings.subscriptions.hidden`, contributed by [@matheusfenolio](https://github.com/matheusfenolio) ([#1258](https://github.com/fclairamb/solidping/issues/1258)) ([dabd6a1](https://github.com/fclairamb/solidping/commit/dabd6a11290de29aad565283006817453ec9d868))


### Bug Fixes

* **dash0:** incident status updates keep the time they were posted at, reported by [@lyonel](https://github.com/lyonel) ([#1253](https://github.com/fclairamb/solidping/issues/1253)) ([becf916](https://github.com/fclairamb/solidping/commit/becf916c1ab2e67664722a282e4f53a0f7a3d615))
* **security:** browser checks keep Chrome's sandbox on outside the `-chrome` image (host installs and private agents); a host that can't sandbox Chrome gets an actionable check error ([#1269](https://github.com/fclairamb/solidping/issues/1269)) ([cf38ff2](https://github.com/fclairamb/solidping/commit/cf38ff2647fdcfa0658843378c0ad631d3c3c908))
* **security:** the production compose encrypts stored secrets by default ([#1259](https://github.com/fclairamb/solidping/issues/1259)) ([2421de6](https://github.com/fclairamb/solidping/commit/2421de61c401c71d4aed999c04fc81701480fd2d))
* **dashboard:** the glance row picker stays on one line on phones ([#1232](https://github.com/fclairamb/solidping/issues/1232)) ([6cf26b3](https://github.com/fclairamb/solidping/commit/6cf26b3e58dd146836d3d9598644351bcbfddf4a))
* **status:** collapsed section headers are centred ([#1229](https://github.com/fclairamb/solidping/issues/1229)) ([9b3a998](https://github.com/fclairamb/solidping/commit/9b3a998b73f3e4a2b3292051a154c214deb8be3f))
* **deps:** Go dependency updates, including posthog-go v2.14.0 and golang.org/x/crypto v0.60.0 ([#1225](https://github.com/fclairamb/solidping/issues/1225), [#1227](https://github.com/fclairamb/solidping/issues/1227), [#1240](https://github.com/fclairamb/solidping/issues/1240), [#1246](https://github.com/fclairamb/solidping/issues/1246), [#1247](https://github.com/fclairamb/solidping/issues/1247), [#1249](https://github.com/fclairamb/solidping/issues/1249), [#1254](https://github.com/fclairamb/solidping/issues/1254), [#1266](https://github.com/fclairamb/solidping/issues/1266)) ([c095d96](https://github.com/fclairamb/solidping/commit/c095d966437b6b042ac31c4cbb7f84d75917de35), [2cc8e29](https://github.com/fclairamb/solidping/commit/2cc8e293da895a8c5d2591bd25fefdd581ff8451), [a229b53](https://github.com/fclairamb/solidping/commit/a229b538d4a366c82fd1c982ef5555a6412a4486), [cf151b0](https://github.com/fclairamb/solidping/commit/cf151b0394cf4f7d1867194ae6a07de2fb2f65b8), [13cde90](https://github.com/fclairamb/solidping/commit/13cde90415de8f4dfc751e689f2a7232b0f1e3fe), [f366e0e](https://github.com/fclairamb/solidping/commit/f366e0ee2dee2b183a8e1df0ae950fed07175a55), [d4dd80f](https://github.com/fclairamb/solidping/commit/d4dd80f7d5c47822ad02325fa22afa463364e821), [d586b98](https://github.com/fclairamb/solidping/commit/d586b983e7cbf1eccecd4b8e51bac17be1cc6636))

## [0.64.0](https://github.com/fclairamb/solidping/compare/v0.63.0...v0.64.0) (2026-12-03)


### Features

* **status-pages:** a section can show its components in 1, 2 or 3 columns, so a long status page needs less scrolling (one column on phones, and the page only gets wider when a section uses columns), requested by [@dani](https://github.com/dani) ([#1224](https://github.com/fclairamb/solidping/issues/1224)) ([38408cf](https://github.com/fclairamb/solidping/commit/38408cf99b889f3c1e03a62b6221bb0f0972ca30))
* **status-pages:** a section's display options are grouped under `settings` in the API: `settings.columns` and `settings.collapsedByDefault`. The top-level `collapsedByDefault` added in v0.63.0 is gone, so API clients that set it must send `settings.collapsedByDefault` instead ([#1224](https://github.com/fclairamb/solidping/issues/1224)) ([38408cf](https://github.com/fclairamb/solidping/commit/38408cf99b889f3c1e03a62b6221bb0f0972ca30))


### Bug Fixes

* **server:** nodes started with `SP_NODE_ROLE=checks` or `jobs` answer the health probe, so a container healthcheck works on them too, reported by [@dani](https://github.com/dani) ([#1218](https://github.com/fclairamb/solidping/issues/1218)) ([b2d49ac](https://github.com/fclairamb/solidping/commit/b2d49ac88d9302deac5e2dcac3fceae2afb70b3b))

## [0.63.0](https://github.com/fclairamb/solidping/compare/v0.62.1...v0.63.0) (2026-12-03)


### Features

* **status-pages:** incidents can set a different impact level on each affected component ([#1210](https://github.com/fclairamb/solidping/issues/1210)) ([6be6f14](https://github.com/fclairamb/solidping/commit/6be6f1434ee0314dd52d0497961469195245bbaf))
* **status-pages:** sections of public status pages can be collapsed, requested by [@dani](https://github.com/dani) ([#1214](https://github.com/fclairamb/solidping/issues/1214)) ([8b65d9c](https://github.com/fclairamb/solidping/commit/8b65d9cf8dc5004c925ca93dcc211e455a175009))
* **checks:** reset a check's history before a given date, requested by [@dani](https://github.com/dani) ([#1213](https://github.com/fclairamb/solidping/issues/1213)) ([16eaa03](https://github.com/fclairamb/solidping/commit/16eaa03f2c6c4635532fbb3ab62b7b6e17dd20bf))
* **dash:** check charts get a Year range ([#1205](https://github.com/fclairamb/solidping/issues/1205)) ([7c3db12](https://github.com/fclairamb/solidping/commit/7c3db12347248827cc6a6cf585e2a60628aa7c36))
* **dash0:** clicking a glance cell opens its graph ([#1206](https://github.com/fclairamb/solidping/issues/1206)) ([289eb9b](https://github.com/fclairamb/solidping/commit/289eb9b0ef70b2fe93fd086c067717b42c17f068))


### Bug Fixes

* **incidents:** an incident is no longer left open when its check is deleted ([#1208](https://github.com/fclairamb/solidping/issues/1208)) ([e4847be](https://github.com/fclairamb/solidping/commit/e4847be5632063ddf11f8c59191fd462e7917c9d))
* **discord:** only a member linked to a SolidPing user can press Acknowledge ([#1199](https://github.com/fclairamb/solidping/issues/1199)) ([88fb776](https://github.com/fclairamb/solidping/commit/88fb776ed3ca1dcef4d9b1b1e59db0b84435861b))
* **dash:** archived chart details load sooner and open from the chart card ([#1204](https://github.com/fclairamb/solidping/issues/1204)) ([ecb8b62](https://github.com/fclairamb/solidping/commit/ecb8b627d38a0bd66a9629609933e462255ecd3b))
* **browser:** a page load is retried once when Chrome reports a network change ([#1217](https://github.com/fclairamb/solidping/issues/1217)) ([4e6e9d2](https://github.com/fclairamb/solidping/commit/4e6e9d2a116536a9075fbe5a8c9300a3e369a616))
* **deploy:** migrations and job claims stay compatible with the previous release during a rolling update ([#1209](https://github.com/fclairamb/solidping/issues/1209)) ([0ae8a29](https://github.com/fclairamb/solidping/commit/0ae8a29ba4889f76afe0302f81f21568721f19b4))
* **deps:** update go-oidc to v3.22.0 and posthog-go to v2.12.1 ([#1219](https://github.com/fclairamb/solidping/issues/1219), [#1207](https://github.com/fclairamb/solidping/issues/1207)) ([2e3554a](https://github.com/fclairamb/solidping/commit/2e3554ad6481fbf51e0343cfc5a1a51bf59a3a80), [5734dbd](https://github.com/fclairamb/solidping/commit/5734dbde1c19672772245e014e21bfba979c71e3))

## [0.62.1](https://github.com/fclairamb/solidping/compare/v0.62.0...v0.62.1) (2026-12-03)


### Bug Fixes

* **notifications:** email alerts now survive SMTP rate limits, and a retry only resends to the recipients that were not delivered yet ([#1191](https://github.com/fclairamb/solidping/issues/1191)) ([0405683](https://github.com/fclairamb/solidping/commit/0405683f5534897008dcb8ce71d52c010e4900f7))
* **dashboard:** check stats load progressively, and results are indexed by organization and time, so large dashboards open faster ([#1195](https://github.com/fclairamb/solidping/issues/1195)) ([a538ac2](https://github.com/fclairamb/solidping/commit/a538ac2e7d5b5431bdcac1daa07cb08b1d58fed6))
* **dash:** graphs zoomed on the past show rollups and archived results instead of empty ranges ([#1194](https://github.com/fclairamb/solidping/issues/1194)) ([4f5de97](https://github.com/fclairamb/solidping/commit/4f5de970f943d13d2f91aed8eb7e0b68d83a570d))
* **branding:** brand image uploads are checked and downscaled before upload, and the response status is logged ([#1193](https://github.com/fclairamb/solidping/issues/1193)) ([528b9bf](https://github.com/fclairamb/solidping/commit/528b9bf1b20e8026e8bd1d9079faca67edd041ca))
* remove the data races found by `go test -race` ([#1190](https://github.com/fclairamb/solidping/issues/1190)) ([24151f4](https://github.com/fclairamb/solidping/commit/24151f41900aa8f8d776d9784a5f6bb8d59f7bd9))
* **security:** bump Go to 1.27.4 (GO-2026-6859) ([#1197](https://github.com/fclairamb/solidping/issues/1197)) ([8e40d3f](https://github.com/fclairamb/solidping/commit/8e40d3f84896bad7372378f24c788f4988b3be2d))
* **deps:** update Go dependencies, including posthog-go v2.9.0 ([#1184](https://github.com/fclairamb/solidping/issues/1184), [#1187](https://github.com/fclairamb/solidping/issues/1187), [#1189](https://github.com/fclairamb/solidping/issues/1189), [#1196](https://github.com/fclairamb/solidping/issues/1196))

## [0.62.0](https://github.com/fclairamb/solidping/compare/v0.61.0...v0.62.0) (2026-12-02)


### Features

* **agents:** agent sealing keys are now post-quantum hybrid keys, can be rotated, and the server can require a minimum agent version ([#1179](https://github.com/fclairamb/solidping/issues/1179)) ([b09cabb](https://github.com/fclairamb/solidping/commit/b09cabbf70f1c4b35a47682c42a6b0d5a0fc1ff1))
* **dashboard:** a dark gray theme, and a System option on the theme switch that follows the OS setting, requested by [@corasaniti](https://github.com/corasaniti) ([#1175](https://github.com/fclairamb/solidping/issues/1175)) ([3e9d4c4](https://github.com/fclairamb/solidping/commit/3e9d4c4cd7cf6ba4a2a896ae3a55eb6740cf7bf8))
* **release:** each release ships a vendored source tarball, so distribution packagers can build offline ([#1180](https://github.com/fclairamb/solidping/issues/1180)) ([a833108](https://github.com/fclairamb/solidping/commit/a833108168292b207218d19dfc61e3f0924d847b))


### Bug Fixes

* **maintenance:** a check created during a maintenance window gets its first status right away instead of staying Waiting until the window ends, reported by [@dani](https://github.com/dani) ([#1170](https://github.com/fclairamb/solidping/issues/1170)) ([07c8dc1](https://github.com/fclairamb/solidping/commit/07c8dc162f4540673029c00ed52edcc994e0c686))
* **security:** enforce a minimum role for Discord and Teams commands, cap the number of regions in a sealing-recipients request, and check where the agent's update directory comes from ([#1178](https://github.com/fclairamb/solidping/issues/1178)) ([b04a813](https://github.com/fclairamb/solidping/commit/b04a8139fd3da8502d72db172593114ae52c4aaf))
* **deps:** update Go dependencies, including `filippo.io/age` v1.4.0, `clickhouse-go/v2` v2.52.0, `posthog-go/v2` v2.8.0 and `vortex-go` v0.3.0 ([#1174](https://github.com/fclairamb/solidping/issues/1174), [#1182](https://github.com/fclairamb/solidping/issues/1182)) ([3c19450](https://github.com/fclairamb/solidping/commit/3c19450bd83bed056d72c35eccf38ce03a3dadb0), [2b045eb](https://github.com/fclairamb/solidping/commit/2b045ebeb40df56bc3ed29d4012bd69df2b2971a))

## [0.61.0](https://github.com/fclairamb/solidping/compare/v0.60.0...v0.61.0) (2026-12-01)


### Features

* **checks:** checks can go through an outbound HTTP proxy or a SOCKS5 tunnel, browser checks included, reported by [@dani](https://github.com/dani); status pages show maintenance windows, requested by [@dani](https://github.com/dani); regions show their readable name instead of their slug, requested by [@Dmistass](https://github.com/Dmistass); the accepted `SP_EMAIL_AUTHTYPE` values are documented, reported by [@dani](https://github.com/dani) ([#1156](https://github.com/fclairamb/solidping/issues/1156)) ([7af2c68](https://github.com/fclairamb/solidping/commit/7af2c683531271ea47f2f15c94dcca929b1f1901))
* **agent:** the agent now updates its own binary when the server asks it to upgrade ([#1164](https://github.com/fclairamb/solidping/issues/1164)) ([d29b1e6](https://github.com/fclairamb/solidping/commit/d29b1e63903aea1f879060b85d61bc54665e660d))
* **status-pages:** add several checks to a status page section at once ([#1146](https://github.com/fclairamb/solidping/issues/1146)) ([84aec00](https://github.com/fclairamb/solidping/commit/84aec00e31d6b0f635369700b493fc87ef1be432))
* **labels:** label filter counts now reflect the checks currently selected ([#1133](https://github.com/fclairamb/solidping/issues/1133)) ([b5b2563](https://github.com/fclairamb/solidping/commit/b5b2563b5b4658bfb1bee2f43c92676f189cf212))


### Bug Fixes

* **security:** harden the Slack integration and the API: cap list filters, escape Slack mentions and interactive replies, enforce a minimum role for Slack commands and the Acknowledge button, bind the install state, keep a Slack connection's workspace identity server-owned, and make the home organization admin-only ([#1163](https://github.com/fclairamb/solidping/issues/1163), [#1162](https://github.com/fclairamb/solidping/issues/1162), [#1136](https://github.com/fclairamb/solidping/issues/1136)) ([d9cb9f9](https://github.com/fclairamb/solidping/commit/d9cb9f9c4e4f12cbc249317ed836ff3bb9a3a41d), [1a7e232](https://github.com/fclairamb/solidping/commit/1a7e232659a452d153f94cb35d64298bde13945f), [7382536](https://github.com/fclairamb/solidping/commit/738253657ee534a0a7842cd01c040bd101621bad))
* **slack:** mention the on-call person by their ID in the alert's workspace, so the mention actually notifies them ([#1134](https://github.com/fclairamb/solidping/issues/1134)) ([9657260](https://github.com/fclairamb/solidping/commit/9657260bfaa7d164abfe658a5a616e7ca75f509f))
* **notifications:** escalated incidents use the 🚨 emoji ([#1154](https://github.com/fclairamb/solidping/issues/1154)) ([231862c](https://github.com/fclairamb/solidping/commit/231862c2e0ab2bb1c5de5865f575240d81c456ce))
* **email:** pace SMTP sends and retry email jobs for longer, with jitter, so bursts no longer hit provider rate limits ([#1143](https://github.com/fclairamb/solidping/issues/1143)) ([238583a](https://github.com/fclairamb/solidping/commit/238583a9cdd3b00a6238c666f957951baee95cc9))
* **status-pages:** a resolved publication keeps its original resolution time when another resolved update is added ([#1147](https://github.com/fclairamb/solidping/issues/1147)) ([2d4ebe6](https://github.com/fclairamb/solidping/commit/2d4ebe636412acb2193e19422b05db5867e0adcf))
* **agent:** a result reported for a deleted job is answered with NOT_FOUND instead of FORBIDDEN ([#1165](https://github.com/fclairamb/solidping/issues/1165)) ([f926e87](https://github.com/fclairamb/solidping/commit/f926e87db05346843ee73d498acc7d75391f3d2c))
* **dashboard:** the private location wizard shows the Docker updater option again ([#1159](https://github.com/fclairamb/solidping/issues/1159)) ([ace716b](https://github.com/fclairamb/solidping/commit/ace716b3afc988e629639b760ddf6e69edb127a0))
* **deps:** update Go dependencies, including `aws-sdk-go-v2/service/s3` v1.117.0, `golang-jwt/jwt/v5` v5.4.0 and `posthog-go/v2` v2.7.0 ([#1161](https://github.com/fclairamb/solidping/issues/1161), [#1131](https://github.com/fclairamb/solidping/issues/1131), [#1149](https://github.com/fclairamb/solidping/issues/1149), [#1141](https://github.com/fclairamb/solidping/issues/1141)) ([874b244](https://github.com/fclairamb/solidping/commit/874b2445e5f7c44040d532f670a7f1b1b827633e), [a4844ba](https://github.com/fclairamb/solidping/commit/a4844ba54e47b1baeb1daf559822dfab5b397539), [1b713f6](https://github.com/fclairamb/solidping/commit/1b713f6a6166a2fce4df8c1ea7b800f82a686e24), [490a2f9](https://github.com/fclairamb/solidping/commit/490a2f90d9807f16559bbd2e8f6e8a43db69e2cd))

## [0.60.0](https://github.com/fclairamb/solidping/compare/v0.59.0...v0.60.0) (2026-11-30)


### Features

* **slack:** run the whole incident lifecycle from Slack: acknowledge, resolve and follow up on incidents without leaving the channel ([#1121](https://github.com/fclairamb/solidping/issues/1121)) ([3e12940](https://github.com/fclairamb/solidping/commit/3e12940c5d2ab8b77961d01cd817bd33eeb94582))
* **status-pages:** custom themes, with light and dark overrides and a gallery of presets to start from ([#1125](https://github.com/fclairamb/solidping/issues/1125)) ([ddecf30](https://github.com/fclairamb/solidping/commit/ddecf30798eea3475026375b9b9714a98dfcc60b))


### Bug Fixes

* **agents:** only ask an agent to upgrade when it is older than the server, reported by [@lyonel](https://github.com/lyonel) ([#1122](https://github.com/fclairamb/solidping/issues/1122)) ([5c16db7](https://github.com/fclairamb/solidping/commit/5c16db766df74a598daa4afb07bcbc13d52973c9))
* **checkers:** suggest mounting the socket's directory when a unix socket connection is refused, reported by [@Morethanevil](https://github.com/Morethanevil) ([#1129](https://github.com/fclairamb/solidping/issues/1129)) ([0bf8cc3](https://github.com/fclairamb/solidping/commit/0bf8cc378c062e8cab8695bfa34721d36f00e47d))
* **dashboard:** checks filter shortcuts, screenshots in bug reports, and label value counts scoped to the current filter ([#1132](https://github.com/fclairamb/solidping/issues/1132)) ([b97ad46](https://github.com/fclairamb/solidping/commit/b97ad4610a812e82358266f39e84dedf96e20b9f))
* **deps:** update `regexp2` to v2.14.0 and `go-msgauth` to v0.7.1 ([#1126](https://github.com/fclairamb/solidping/issues/1126), [#1115](https://github.com/fclairamb/solidping/issues/1115)) ([c7cf28a](https://github.com/fclairamb/solidping/commit/c7cf28abc6f4b9d95dd1aebb57e6e790d93b3a88), [ab8b54b](https://github.com/fclairamb/solidping/commit/ab8b54b97c730ace9537adb6cd2af7744744d593))

## [0.59.0](https://github.com/fclairamb/solidping/compare/v0.58.0...v0.59.0) (2026-11-29)


### Features

* **dashboard:** the "at a glance" card lets you choose how many checks it shows ([#1111](https://github.com/fclairamb/solidping/issues/1111)) ([261bbf0](https://github.com/fclairamb/solidping/commit/261bbf0334047526924dca13761f77eff33b52c8))


### Bug Fixes

* **i18n:** the language picker shows language codes instead of country flags, reported by [@lyonel](https://github.com/lyonel) ([#1114](https://github.com/fclairamb/solidping/issues/1114)) ([ba167c3](https://github.com/fclairamb/solidping/commit/ba167c3b8f22c0c02abaebe3b038be4db7097a1c))
* **docs:** the suggested `docker run` command now sets a restart policy ([#1112](https://github.com/fclairamb/solidping/issues/1112)) ([94663cc](https://github.com/fclairamb/solidping/commit/94663cc545477c66b0835784ae0a302849de0aa2))
* **vendor-status:** the nightly catalog test exempts RSS feeds (Azure), which list no components ([#1106](https://github.com/fclairamb/solidping/issues/1106)) ([92748ad](https://github.com/fclairamb/solidping/commit/92748ad3282ae4bd3e032d5029b6fea83fff86ce))

## [0.58.0](https://github.com/fclairamb/solidping/compare/v0.57.1...v0.58.0) (2026-11-29)


### Features

* **results:** archived result details are read back: the API and the dashboard show the individual results a compaction moved to the result archive, and the chart of a zoomed past window draws them ([#1098](https://github.com/fclairamb/solidping/issues/1098), [#1102](https://github.com/fclairamb/solidping/issues/1102)) ([5e05e64](https://github.com/fclairamb/solidping/commit/5e05e64ade3cfbdc913bbb16e8cbaaa98e453f6c), [75dd6cc](https://github.com/fclairamb/solidping/commit/75dd6cc7a5f2e061d4f04cb59d20e8e72e86ad05))
* **vendor-status:** the vendor status check reads many more status page formats: Uptime.com (format detected on the first run), requested by [@d4rk22](https://github.com/d4rk22) ([#1099](https://github.com/fclairamb/solidping/issues/1099)) ([d10f412](https://github.com/fclairamb/solidping/commit/d10f41293177657a749dde5f87d989b96f2e653b)); Instatus, Better Stack, Status.io, UptimeRobot and Statuspal; self-hosted Gatus, Cachet and Uptime Kuma; the Google Cloud and AWS status pages; Slack's status API and plain RSS/Atom feeds ([#1101](https://github.com/fclairamb/solidping/issues/1101)) ([2939b72](https://github.com/fclairamb/solidping/commit/2939b7244acbc943e5d949fc578bff7fb191ef97))
* **dash0:** the Timing chart follows the shown window (zoom or selected range, same axis as the response time chart), shows missing data, and has the same Full range switch ([#1105](https://github.com/fclairamb/solidping/issues/1105), [#1104](https://github.com/fclairamb/solidping/issues/1104)) ([2b11f5c](https://github.com/fclairamb/solidping/commit/2b11f5c962de891c006033f44ad0839bab10a2ea), [89fa217](https://github.com/fclairamb/solidping/commit/89fa21797f46745d9944c8012d5f37ab720dc8d2))


### Bug Fixes

* **deps:** vortex-go updated to v0.2.1 ([#1103](https://github.com/fclairamb/solidping/issues/1103)) ([20477df](https://github.com/fclairamb/solidping/commit/20477df3c6b35d18bd3c4d79b1a4c4d26c68ca9e))

## [0.57.1](https://github.com/fclairamb/solidping/compare/v0.57.0...v0.57.1) (2026-11-28)


### Upgrade note

Secret organization parameters are no longer sealed while a direct-DB worker older than 0.57.0 is still running: the server logs a warning, keeps new secret values in plaintext, and seals them once every worker has caught up (retried every 5 minutes). Upgrade the workers to finish the rollout.

### Bug Fixes

* **security:** secret organization parameters are sealed safely during rolling upgrades, a `${param:}` value that is not a scalar fails as unresolved, and a DNSBL check with an invalid zone reports `error` instead of `up` ([#1096](https://github.com/fclairamb/solidping/issues/1096)) ([013b78e](https://github.com/fclairamb/solidping/commit/013b78e4f2557b12757fc81063586074026c8a2b))
* **security:** user values (check names, incident comments, actor names, failure reasons) are escaped in chat notification markup ([#1093](https://github.com/fclairamb/solidping/issues/1093)) ([6bd9dfa](https://github.com/fclairamb/solidping/commit/6bd9dfa7a798a202e494c717b89debace0c612a4))
* **activity:** member and role-change entries name the member and show the role change, such as `Viewer → Admin` ([#1096](https://github.com/fclairamb/solidping/issues/1096)) ([013b78e](https://github.com/fclairamb/solidping/commit/013b78e4f2557b12757fc81063586074026c8a2b))
* **dash0:** an expanded check group loads its checks without scrolling to the bottom of the list, and the MCP page shows its self-hosted caveat only on self-hosted instances ([#1096](https://github.com/fclairamb/solidping/issues/1096)) ([013b78e](https://github.com/fclairamb/solidping/commit/013b78e4f2557b12757fc81063586074026c8a2b))
* **deps:** Go dependencies updated, including goja 516d13c and posthog-go v2.6.0 ([#1090](https://github.com/fclairamb/solidping/issues/1090), [#1095](https://github.com/fclairamb/solidping/issues/1095))

## [0.57.0](https://github.com/fclairamb/solidping/compare/v0.56.0...v0.57.0) (2026-11-28)


### Features

* **checks:** a native host resource check watches disk, memory and CPU usage ([#1088](https://github.com/fclairamb/solidping/issues/1088)) ([72e38e5](https://github.com/fclairamb/solidping/commit/72e38e505e22b6bc4685fd85f36cdc6553fd13c1))
* **status-pages:** signed-in organization members can view private status pages, with a "private page" banner, and the status page form keeps its actions sticky, reported by [@Jared-Is-Coding](https://github.com/Jared-Is-Coding) ([#1074](https://github.com/fclairamb/solidping/issues/1074), [#1082](https://github.com/fclairamb/solidping/issues/1082)) ([12134b3](https://github.com/fclairamb/solidping/commit/12134b34312f223c61c42f687bc0dace735817ee), [e0fc135](https://github.com/fclairamb/solidping/commit/e0fc13555bbe3df5d91ef4b325ba96a22c21df4f))
* **status-page:** upcoming maintenance windows are shown on the status page ([#1087](https://github.com/fclairamb/solidping/issues/1087)) ([e54a3ae](https://github.com/fclairamb/solidping/commit/e54a3ae44ecfa77a28ba70bb2464a8bebf49e7fe))
* **notifications:** interactive Mattermost notifications built with Blocks, contributed by [@YANANEER](https://github.com/YANANEER) ([#1085](https://github.com/fclairamb/solidping/issues/1085)) ([8914bdb](https://github.com/fclairamb/solidping/commit/8914bdb7b7256d7fe759d440562f79f98f300aaa))
* **cli:** `sp checks list --watch` and `sp incidents list --watch` give a live view over the org event socket, polling when it is unavailable, with a `-o jsonl` output ([#1082](https://github.com/fclairamb/solidping/issues/1082)) ([e0fc135](https://github.com/fclairamb/solidping/commit/e0fc13555bbe3df5d91ef4b325ba96a22c21df4f))
* **agent:** agents and private locations can be renamed ([#1066](https://github.com/fclairamb/solidping/issues/1066)) ([6bc8c2a](https://github.com/fclairamb/solidping/commit/6bc8c2a889d7e9df251e0be5e7e0ac3a9ac631ee))
* **entitlements:** the Free plan includes 5 WhatsApp alerts a month ([#1069](https://github.com/fclairamb/solidping/issues/1069)) ([cf44c5a](https://github.com/fclairamb/solidping/commit/cf44c5a2f2d2f71b27972cb109a044019df4ef26))
* **dash0:** the usage page has an "Ask for more" link ([#1070](https://github.com/fclairamb/solidping/issues/1070)) ([b76e758](https://github.com/fclairamb/solidping/commit/b76e758392285cf9484320bea2bca705aab1a6ab))


### Bug Fixes

* **security:** secret organization parameters are sealed at rest, the Docker socket check uses an allowlist, and agent results are masked server-side ([#1075](https://github.com/fclairamb/solidping/issues/1075)) ([b0d4b30](https://github.com/fclairamb/solidping/commit/b0d4b30188888322e559b2bf47ecc2e5e3a4f9b1))
* **db:** worker heartbeats no longer take 0.5 to 2 s on PostgreSQL ([#1077](https://github.com/fclairamb/solidping/issues/1077)) ([cd5562e](https://github.com/fclairamb/solidping/commit/cd5562e67f806b69f9412857d09c40a526073e95))
* **agent:** a deleted agent can enroll again, and the agent role and server URL are inferred ([#1065](https://github.com/fclairamb/solidping/issues/1065)) ([11259fd](https://github.com/fclairamb/solidping/commit/11259fdc8605c638b2999b08774041e475f3c137))
* **archive:** only raw results are archived, never hour summaries ([#1080](https://github.com/fclairamb/solidping/issues/1080)) ([5c07a1d](https://github.com/fclairamb/solidping/commit/5c07a1d49936544537fbbf60b9ecac82dea813dd))
* **dash0:** Esc leaves an empty new-check form, "Server" is in the command palette, and API errors are shown explicitly ([#1068](https://github.com/fclairamb/solidping/issues/1068)) ([e403f69](https://github.com/fclairamb/solidping/commit/e403f69fdf6a9bc75821beb259d6560acee6b7b5))
* **deps:** Go dependencies updated, including vortex-go v0.2.0, posthog-go v2.5.0 and regexp2 v2.13.3 ([#1062](https://github.com/fclairamb/solidping/issues/1062), [#1064](https://github.com/fclairamb/solidping/issues/1064), [#1073](https://github.com/fclairamb/solidping/issues/1073), [#1076](https://github.com/fclairamb/solidping/issues/1076), [#1081](https://github.com/fclairamb/solidping/issues/1081), [#1086](https://github.com/fclairamb/solidping/issues/1086), [#1089](https://github.com/fclairamb/solidping/issues/1089))

## [0.56.0](https://github.com/fclairamb/solidping/compare/v0.55.0...v0.56.0) (2026-11-26)


### Features

* **agents:** agents declare the check types they support, out-of-date agents get a notice, and a compatibility window keeps older agents working ([#1058](https://github.com/fclairamb/solidping/issues/1058)) ([f95e4f8](https://github.com/fclairamb/solidping/commit/f95e4f814dcdd915f2ca4220d150f35742d082e3))
* **docker:** daemon mode: a Docker check with no container set pings the Docker daemon itself ([#1057](https://github.com/fclairamb/solidping/issues/1057)) ([fc6309d](https://github.com/fclairamb/solidping/commit/fc6309d0e59fcc9ed5387928c768d39b4709da71))
* **dash0:** keyboard shortcuts: Esc resets filters, / focuses search, Cmd+Enter saves ([#1050](https://github.com/fclairamb/solidping/issues/1050)) ([322dc8d](https://github.com/fclairamb/solidping/commit/322dc8d7a5f8cd45062a82254db137f4b4ed96a7))


### Bug Fixes

* **security:** resolved secret references are masked in stored check results, error and pre-probe error results included, and SAML and VAPID private keys are sealed at rest ([#1045](https://github.com/fclairamb/solidping/issues/1045), [#1060](https://github.com/fclairamb/solidping/issues/1060), [#1061](https://github.com/fclairamb/solidping/issues/1061)) ([a4dec9b](https://github.com/fclairamb/solidping/commit/a4dec9b4f12cbdf1c91feff438332f5e2b1cbec2), [7e52c7f](https://github.com/fclairamb/solidping/commit/7e52c7f86eb51d6084bf6b2d7558e2aed5ade8ee), [5d8d244](https://github.com/fclairamb/solidping/commit/5d8d24474e5f02d3ccbf172e35368beff4b3648a))
* **auth:** OIDC issuer URLs are accepted with or without a trailing slash, and the email is read from userinfo when the ID token lacks it ([#1052](https://github.com/fclairamb/solidping/issues/1052), [#1053](https://github.com/fclairamb/solidping/issues/1053)) ([f1806c2](https://github.com/fclairamb/solidping/commit/f1806c2d69c9e1a321ec24d574a7c41001b3dcc7), [344783c](https://github.com/fclairamb/solidping/commit/344783c9fcc2ab567091258aa9b7dc51d023c446))
* **checks:** a Unix socket check shows its socket path as the target ([#1053](https://github.com/fclairamb/solidping/issues/1053)) ([344783c](https://github.com/fclairamb/solidping/commit/344783c9fcc2ab567091258aa9b7dc51d023c446))
* **dash0:** the sidebar menu shows that it scrolls, and its scrollbar no longer covers the items ([#1056](https://github.com/fclairamb/solidping/issues/1056)) ([2860ce8](https://github.com/fclairamb/solidping/commit/2860ce84b36781c69e0256837dc6bc1d742e8cf8))
* **i18n:** Simplified Chinese translations updated, with the SAML term 断言 restored ([#1043](https://github.com/fclairamb/solidping/issues/1043), [#1051](https://github.com/fclairamb/solidping/issues/1051)) ([fe47c1d](https://github.com/fclairamb/solidping/commit/fe47c1d53022f26e4ccf9f99fb4f6e223341556c), [9229687](https://github.com/fclairamb/solidping/commit/922968776659f43d550ca1d866564d08144e0691))
* **deps:** Go dependencies updated (non-major) ([#1049](https://github.com/fclairamb/solidping/issues/1049), [#1054](https://github.com/fclairamb/solidping/issues/1054), [#1059](https://github.com/fclairamb/solidping/issues/1059))

## [0.55.0](https://github.com/fclairamb/solidping/compare/v0.54.1...v0.55.0) (2026-11-25)


### Features

* **checks:** existing checks can target a Unix socket, and a new systemd check watches a unit's state, requested by [@Morethanevil](https://github.com/Morethanevil) ([#1006](https://github.com/fclairamb/solidping/issues/1006)) ([410a7ae](https://github.com/fclairamb/solidping/commit/410a7aeaff5b268403ffa809211719a2d2c2ed60))
* **auth:** SSO provider settings apply live without a restart, the auth settings cards collapse, and ntfy notifications accept an access token, reported by [@Jared-Is-Coding](https://github.com/Jared-Is-Coding) ([#1030](https://github.com/fclairamb/solidping/issues/1030)) ([3daa03b](https://github.com/fclairamb/solidping/commit/3daa03b79eed13bf678056860fcae79408f4fbad))
* **events:** a private event feed per organization, Ansible deployment docs, and validation of Redis socket targets, reported by [@Morethanevil](https://github.com/Morethanevil) ([#1017](https://github.com/fclairamb/solidping/issues/1017)) ([a901e1b](https://github.com/fclairamb/solidping/commit/a901e1bcd828f99ce32cd78a8dd3dd99a1c09b8f))
* **i18n:** Simplified Chinese, contributed by [@YANANEER](https://github.com/YANANEER), in the app and in the showcase stills and video ([#1022](https://github.com/fclairamb/solidping/issues/1022), [#1031](https://github.com/fclairamb/solidping/issues/1031)) ([0b44fad](https://github.com/fclairamb/solidping/commit/0b44fad18fe447e67bbaf25130f3c222d071a049), [fc9d886](https://github.com/fclairamb/solidping/commit/fc9d886f3e2e19cce90b5d362311bfa28e7a108d))
* **archive:** optional Vortex archive of compacted results in the file storage ([#1024](https://github.com/fclairamb/solidping/issues/1024)) ([22273a1](https://github.com/fclairamb/solidping/commit/22273a17cfcd569700bdc36699c4e1fe76e78a31))


### Bug Fixes

* **dash:** a check's description can be edited in the check form ([#1037](https://github.com/fclairamb/solidping/issues/1037)) ([a1bc8ce](https://github.com/fclairamb/solidping/commit/a1bc8cee46f03e9b4264cc38e5b229376a26de99))
* **dash:** the overview shows `host:port` as the check target, reported by [@Morethanevil](https://github.com/Morethanevil) ([#1001](https://github.com/fclairamb/solidping/issues/1001)) ([5b64f04](https://github.com/fclairamb/solidping/commit/5b64f0459fa027790797958c69143092e74694e8))
* **docker:** a refused local Docker socket is explained, with how to grant access, reported by [@Morethanevil](https://github.com/Morethanevil) ([#1008](https://github.com/fclairamb/solidping/issues/1008)) ([4f8e49e](https://github.com/fclairamb/solidping/commit/4f8e49e3186ee773aeb8fcceb8c5fa7024bde149))
* **agent:** agent containers report healthy while connected to their server, reported by [@Morethanevil](https://github.com/Morethanevil); the rollout skips agents older than auto-upgrade, and the aggregation budget log is clearer ([#1007](https://github.com/fclairamb/solidping/issues/1007), [#1016](https://github.com/fclairamb/solidping/issues/1016)) ([ba5e73d](https://github.com/fclairamb/solidping/commit/ba5e73ddd4e787a8258c40d02ddb18a772addc79), [599fee6](https://github.com/fclairamb/solidping/commit/599fee6ad3742ea7acb1d3f0b57a08c42d54b1a4))
* **security:** secret system parameters are encrypted at rest and the legacy ntfy token is treated as a secret ([#1033](https://github.com/fclairamb/solidping/issues/1033)) ([c72df38](https://github.com/fclairamb/solidping/commit/c72df3807264f8c2fdfcc8a1ed85ede7cd263e1c))
* **security:** hardened checks: the MongoDB client is built from structured options, the PostgreSQL check refuses a filesystem-path host, check search terms are capped, and sealed secrets are bound to socket targets ([#1010](https://github.com/fclairamb/solidping/issues/1010), [#1011](https://github.com/fclairamb/solidping/issues/1011), [#1012](https://github.com/fclairamb/solidping/issues/1012)) ([0e3fbf7](https://github.com/fclairamb/solidping/commit/0e3fbf723ce13fcd9ad5dc7c5c112b17a5c88e09), [6fc10e4](https://github.com/fclairamb/solidping/commit/6fc10e48f5c7b37dac7fe4b09efa63764cab5a4e), [c5d384d](https://github.com/fclairamb/solidping/commit/c5d384dcf5595cd5f356a118f52cdedf26019917))
* **ci:** a release is marked latest only once its binaries are attached ([#1034](https://github.com/fclairamb/solidping/issues/1034)) ([4376542](https://github.com/fclairamb/solidping/commit/4376542467d147121eeb90c03ebe6aa0e6db79dc))
* **deps:** Go dependency updates, including go-pretty v6.9.3, ojg v1.28.10 and posthog-go v2.2.1 ([#1004](https://github.com/fclairamb/solidping/issues/1004), [#1019](https://github.com/fclairamb/solidping/issues/1019), [#1021](https://github.com/fclairamb/solidping/issues/1021), [#1028](https://github.com/fclairamb/solidping/issues/1028), [#1039](https://github.com/fclairamb/solidping/issues/1039))

## [0.54.1](https://github.com/fclairamb/solidping/compare/v0.54.0...v0.54.1) (2026-11-23)


### Bug Fixes

* **checks:** a multi-word search matches checks whose name or slug contains every word, and `%` or `_` are matched literally ([#990](https://github.com/fclairamb/solidping/issues/990)) ([8d26677](https://github.com/fclairamb/solidping/commit/8d2667762d22f17ee0969224f940273cf417eb8e))
* **webhooks:** 4xx replies are permanent failures; 5xx, 429 and 408 are retried, honouring `Retry-After`, with the same `webhook-id` on every retry ([#990](https://github.com/fclairamb/solidping/issues/990)) ([8d26677](https://github.com/fclairamb/solidping/commit/8d2667762d22f17ee0969224f940273cf417eb8e))
* **ios:** diagnostics to track down sessions lost on iOS Safari; the escalation policy editor no longer logs a React warning ([#990](https://github.com/fclairamb/solidping/issues/990)) ([8d26677](https://github.com/fclairamb/solidping/commit/8d2667762d22f17ee0969224f940273cf417eb8e))

## [0.54.0](https://github.com/fclairamb/solidping/compare/v0.53.0...v0.54.0) (2026-11-23)


### Features

* **agents:** private-location agents now upgrade themselves automatically to the server's version ([#985](https://github.com/fclairamb/solidping/issues/985)) ([a03b2f6](https://github.com/fclairamb/solidping/commit/a03b2f68cac07b7f7fbea563d9dd5591e60bc563))


### Bug Fixes

* **agent:** private locations can now report Warning and Degraded results, which were rejected before ([#983](https://github.com/fclairamb/solidping/issues/983)) ([1414991](https://github.com/fclairamb/solidping/commit/1414991924cea06f5e27e54820f3c8e69ac7fe14))
* **security:** bound the throttle that limits the logging of rejected agent results ([#988](https://github.com/fclairamb/solidping/issues/988)) ([c971ecd](https://github.com/fclairamb/solidping/commit/c971ecd4ade44791cce6241e3decf751553b18c8))
* **deps:** update github.com/dop251/goja to 35fdc4b ([#982](https://github.com/fclairamb/solidping/issues/982)) ([7ab48c5](https://github.com/fclairamb/solidping/commit/7ab48c5e71305c99d0847296cc4af41789aa5f08))

## [0.53.0](https://github.com/fclairamb/solidping/compare/v0.52.0...v0.53.0) (2026-11-22)


### Features

* **auth:** OIDC-only sign-in mode, with admin roles granted from the identity provider's groups ([#966](https://github.com/fclairamb/solidping/issues/966)) ([1b51f89](https://github.com/fclairamb/solidping/commit/1b51f898e7fcf279af841177fad43a8450655604))
* **service:** `install` writes a `config.env` file that the systemd unit loads through `EnvironmentFile` ([#948](https://github.com/fclairamb/solidping/issues/948)) ([e4b7fc4](https://github.com/fclairamb/solidping/commit/e4b7fc4190438df2594becce519cb9b425ed0ddb))


### Bug Fixes

* **security:** admin rights granted from OIDC groups stay revocable, resolved notification channel references are masked, and browser check popups are contained ([#976](https://github.com/fclairamb/solidping/issues/976)) ([6e0f09e](https://github.com/fclairamb/solidping/commit/6e0f09e46b6d4de164cce4625a44c4c3c8fe57f7))
* **security:** WebRTC is blocked around the browser egress proxy, and an invalid `?lang=` no longer breaks a status page ([#957](https://github.com/fclairamb/solidping/issues/957)) ([79bdc82](https://github.com/fclairamb/solidping/commit/79bdc82985b42ca57f87b8826466a52e729ebdd9))
* **aggregation:** the raw results backlog is drained in a single run, and the aggregation lag is logged ([#978](https://github.com/fclairamb/solidping/issues/978)) ([26b93cd](https://github.com/fclairamb/solidping/commit/26b93cd90e1dc6dd711fe8635a42349702e5a7fd))
* **auth:** OAuth code-exchange failures are logged and shown, including a refused sign-in on the invitation page ([#959](https://github.com/fclairamb/solidping/issues/959), [#974](https://github.com/fclairamb/solidping/issues/974)) ([a20f951](https://github.com/fclairamb/solidping/commit/a20f9513c23aae0de7dcaeffddaac6d6c229ab42), [c4a8dca](https://github.com/fclairamb/solidping/commit/c4a8dca5918a874863d4613306c5d83926d94db5))
* SMTP 4xx replies are retried, agent authentication answers 503 on a database error, and check group lookups are scoped to the organization ([#973](https://github.com/fclairamb/solidping/issues/973)) ([88179aa](https://github.com/fclairamb/solidping/commit/88179aaa9e00b5f824a7becebe009f1944ff9212))
* stricter email validation, a guard against translator crashes, unique slugs for cloned checks, and watchdog pauses ([#959](https://github.com/fclairamb/solidping/issues/959)) ([a20f951](https://github.com/fclairamb/solidping/commit/a20f9513c23aae0de7dcaeffddaac6d6c229ab42))
* **deps:** Go dependency updates: goja, oapi-codegen v2.9.0, mongo-driver v2.10.1 and non-major bumps ([#950](https://github.com/fclairamb/solidping/issues/950), [#955](https://github.com/fclairamb/solidping/issues/955), [#968](https://github.com/fclairamb/solidping/issues/968), [#972](https://github.com/fclairamb/solidping/issues/972), [#975](https://github.com/fclairamb/solidping/issues/975), [#979](https://github.com/fclairamb/solidping/issues/979))

## [0.52.0](https://github.com/fclairamb/solidping/compare/v0.51.0...v0.52.0) (2026-11-19)


### Features

* **checks:** JS browser checks import Pingdom TMS and Chrome Recorder scripts, with named steps, test runs, richer selectors and basic auth ([#909](https://github.com/fclairamb/solidping/issues/909)) ([1240c57](https://github.com/fclairamb/solidping/commit/1240c57ffebc1369016132d6aae69ca5d634ea25))
* **email:** email checks get a maximum delivery delay, latency measured from the Date header, and missed-probe detection ([#938](https://github.com/fclairamb/solidping/issues/938)) ([8489326](https://github.com/fclairamb/solidping/commit/848932693a8ff2e4815813052af7ce24af911cc0))
* status updates in several languages, a random first admin password, and Postgres over a Unix socket ([#939](https://github.com/fclairamb/solidping/issues/939)) ([a69424f](https://github.com/fclairamb/solidping/commit/a69424f2b1f309b9765d5d38e0685848197524fe))
* **dash0:** switch the dashboard language with `?lang=` on any URL ([#926](https://github.com/fclairamb/solidping/issues/926)) ([c2640ae](https://github.com/fclairamb/solidping/commit/c2640ae40578705e0e17da6973206422836e5577))
* **showcase:** dashboard stills and the published video in any dashboard language ([#925](https://github.com/fclairamb/solidping/issues/925), [#932](https://github.com/fclairamb/solidping/issues/932)) ([5104606](https://github.com/fclairamb/solidping/commit/51046063946409d3ae7ff1b5a32aaf4c08bf796e), [d940da5](https://github.com/fclairamb/solidping/commit/d940da5b6d0588182f5bf151cfd10cc2b968e65c))


### Bug Fixes

* **security:** no paging contacts through impersonation or PATs, shared MCP probe caps, browser WebSocket egress, analytics key replay ([#946](https://github.com/fclairamb/solidping/issues/946)) ([8d51875](https://github.com/fclairamb/solidping/commit/8d51875eecbbd78f1e276ddf2b0b8b8c9a26f839))
* **security:** per-organization test-run slots; typed credentials of imported transaction checks go to secrets ([#933](https://github.com/fclairamb/solidping/issues/933)) ([51914b3](https://github.com/fclairamb/solidping/commit/51914b3daa0c1c93f18248889745405d230d1cf6))
* **security:** Telegram bot membership and role checks, admin-only email suppressions, import payload masked in replays ([#914](https://github.com/fclairamb/solidping/issues/914)) ([55ffc4b](https://github.com/fclairamb/solidping/commit/55ffc4baa5c280a44ad41ba92b2624ec44f3fce8))
* **i18n:** generated incident, status-page and validation text is translated ([#913](https://github.com/fclairamb/solidping/issues/913)) ([92bb05a](https://github.com/fclairamb/solidping/commit/92bb05a4004c6d9efe3a6a456505db5aa2228ea2)); chart dates follow the dashboard language ([#928](https://github.com/fclairamb/solidping/issues/928)) ([eae2951](https://github.com/fclairamb/solidping/commit/eae29513f024c648f518c0469d8480c70b8916e4)); German says "Check" instead of "Prüfung" ([#910](https://github.com/fclairamb/solidping/issues/910)) ([696dcf8](https://github.com/fclairamb/solidping/commit/696dcf8a56781bb217aa76bd086a7c83256d4143))
* DMARC temperror cause, reaper regions, force-expanded group headers ([#934](https://github.com/fclairamb/solidping/issues/934)) ([99f955d](https://github.com/fclairamb/solidping/commit/99f955d273cec48c94f873b010da0e259db95898))
* Slack events handled after the ack, region badge clicks, WHOIS deadline, legacy agent warning, empty check groups ([#917](https://github.com/fclairamb/solidping/issues/917)) ([65b00e2](https://github.com/fclairamb/solidping/commit/65b00e24d4c9eb211699d539f779ae4a7ee6bbce))
* **deps:** Go dependency updates: goja, posthog-go v2, standard-webhooks v1, a2a-go v2.9.0, amqp091-go v1.17.0, golang.org/x/net v0.63.0 and non-major bumps ([#907](https://github.com/fclairamb/solidping/issues/907), [#911](https://github.com/fclairamb/solidping/issues/911), [#916](https://github.com/fclairamb/solidping/issues/916), [#920](https://github.com/fclairamb/solidping/issues/920), [#922](https://github.com/fclairamb/solidping/issues/922), [#923](https://github.com/fclairamb/solidping/issues/923), [#924](https://github.com/fclairamb/solidping/issues/924), [#927](https://github.com/fclairamb/solidping/issues/927), [#929](https://github.com/fclairamb/solidping/issues/929), [#930](https://github.com/fclairamb/solidping/issues/930), [#931](https://github.com/fclairamb/solidping/issues/931), [#935](https://github.com/fclairamb/solidping/issues/935), [#940](https://github.com/fclairamb/solidping/issues/940))


## [0.51.0](https://github.com/fclairamb/solidping/compare/v0.50.2...v0.51.0) (2026-11-16)


### Features

* **import:** import your checks from Pingdom ([#904](https://github.com/fclairamb/solidping/issues/904)) ([7914164](https://github.com/fclairamb/solidping/commit/7914164d76a483b7923dcee551a260ee7aa8717b))
* **insights:** choose the period the insights cover ([#904](https://github.com/fclairamb/solidping/issues/904)) ([7914164](https://github.com/fclairamb/solidping/commit/7914164d76a483b7923dcee551a260ee7aa8717b))
* **jobs:** retried jobs log at a level that matches their outcome ([#904](https://github.com/fclairamb/solidping/issues/904)) ([7914164](https://github.com/fclairamb/solidping/commit/7914164d76a483b7923dcee551a260ee7aa8717b))


### Bug Fixes

* **security:** SAML logins cross-check the NameID namespace (GO-2026-6909) ([#896](https://github.com/fclairamb/solidping/issues/896)) ([df0d7b6](https://github.com/fclairamb/solidping/commit/df0d7b6433655d6d8874d9d151e84d8fb28de256))
* **security:** known development JWT secrets, including the ones shown in the docs, are rejected as placeholders ([#895](https://github.com/fclairamb/solidping/issues/895), [#903](https://github.com/fclairamb/solidping/issues/903)) ([1cad98a](https://github.com/fclairamb/solidping/commit/1cad98a523f5b27cae47220631394ad4c22088ee), [6b432e0](https://github.com/fclairamb/solidping/commit/6b432e07442dbcdc779cec2e6096c81f6268788d)), closes [#892](https://github.com/fclairamb/solidping/issues/892)
* **security:** the pre-authentication body buffer of ServiceSignature is capped ([#894](https://github.com/fclairamb/solidping/issues/894)) ([c4da4c5](https://github.com/fclairamb/solidping/commit/c4da4c5feac08f7c99c8b6caef605db1d6751e07)), closes [#892](https://github.com/fclairamb/solidping/issues/892)
* **security:** status pages bound `historyDays`, replays mask the tokens of check configs, and JavaScript checks apply the redirect policy to websockets ([#903](https://github.com/fclairamb/solidping/issues/903)) ([6b432e0](https://github.com/fclairamb/solidping/commit/6b432e07442dbcdc779cec2e6096c81f6268788d))

## [0.50.2](https://github.com/fclairamb/solidping/compare/v0.50.1...v0.50.2) (2026-11-15)


### Bug Fixes

* **incidents:** incidents that recover on their own now show up in the insights, and disabled checks no longer weigh on a status page's overall status ([#893](https://github.com/fclairamb/solidping/issues/893)) ([450955d](https://github.com/fclairamb/solidping/commit/450955d69610f9e65107fd581d4f8578a2b30a97))
* **deps:** update the OpenTelemetry log SDK to v1.47.0 ([#889](https://github.com/fclairamb/solidping/issues/889)) ([55775c6](https://github.com/fclairamb/solidping/commit/55775c6101c010df0702765e9bd14354ba9487c1))

## [0.50.1](https://github.com/fclairamb/solidping/compare/v0.50.0...v0.50.1) (2026-11-15)


### Bug Fixes

* **storage:** file uploads that S3 rejects as an invalid request are now retried once ([#887](https://github.com/fclairamb/solidping/issues/887)) ([bc98c95](https://github.com/fclairamb/solidping/commit/bc98c9555d6c1770084dbe7f6db3427e4da65b0b))

## [0.50.0](https://github.com/fclairamb/solidping/compare/v0.49.3...v0.50.0) (2026-11-15)


### Features

* **insights:** new incident insights page, and insights in the uptime report ([#862](https://github.com/fclairamb/solidping/issues/862)) ([e0f9b6a](https://github.com/fclairamb/solidping/commit/e0f9b6a77a47b792ab4a0283bae2af27413b8e7a))


### Bug Fixes

* **security:** safer header policy on redirects, email checks on deleted organizations, tokens kept out of the session replay ([#880](https://github.com/fclairamb/solidping/issues/880)) ([cc8d0a5](https://github.com/fclairamb/solidping/commit/cc8d0a52a1edec2a7eb677b63d187a3946997a84))
* **checks:** a restarted worker frees its check leases, workers wake up on new checks, and the disable toggle works reliably ([#879](https://github.com/fclairamb/solidping/issues/879), [#885](https://github.com/fclairamb/solidping/issues/885)) ([5543a4c](https://github.com/fclairamb/solidping/commit/5543a4c21dc989a512d0a6a35231f07b21204bf7), [829f43b](https://github.com/fclairamb/solidping/commit/829f43bb18a1fe0d6b4ba84dbd854f718e134ba5))
* **ui:** checks menu on phones, UI state restored in the right order, quieter status page logs, steadier E2E tests ([#879](https://github.com/fclairamb/solidping/issues/879), [#885](https://github.com/fclairamb/solidping/issues/885))
* **deps:** update github.com/slack-go/slack to v0.36.0 ([#878](https://github.com/fclairamb/solidping/issues/878)) ([a50d878](https://github.com/fclairamb/solidping/commit/a50d87825d3f58b58102d586814d43428b0c97fc))

## [0.49.3](https://github.com/fclairamb/solidping/compare/v0.49.2...v0.49.3) (2026-11-14)


### Bug Fixes

* **security:** email checks now use unique tokens minted by the server, and redirects to another origin no longer forward the Referer header or the request body ([#876](https://github.com/fclairamb/solidping/issues/876)) ([ebf9f07](https://github.com/fclairamb/solidping/commit/ebf9f07713b4be9c3ac707dee45e9eaf9488a582))
* **sqlite:** SolidPing now builds and runs on riscv64, contributed by [@MichaIng](https://github.com/MichaIng) ([#875](https://github.com/fclairamb/solidping/issues/875)) ([c710c8b](https://github.com/fclairamb/solidping/commit/c710c8b6b56e735413aabf35315075e41896c64b))
* **deps:** Go dependencies updated to their latest non-major versions ([#873](https://github.com/fclairamb/solidping/issues/873)) ([6f1ece8](https://github.com/fclairamb/solidping/commit/6f1ece8baaacd7a214af44f52abeaaa816ef112d))

## [0.49.2](https://github.com/fclairamb/solidping/compare/v0.49.1...v0.49.2) (2026-11-13)


### Bug Fixes

* **dash0:** an email check's SPF, DKIM, DMARC and blocklist options can now be changed on its edit page ([#868](https://github.com/fclairamb/solidping/issues/868)) ([612be13](https://github.com/fclairamb/solidping/commit/612be13d7c0f37bb93afcd3a2ecd0ed8221ce4f3))
* **deps:** Go dependencies updated to their latest non-major versions ([#871](https://github.com/fclairamb/solidping/issues/871)) ([4d2f10b](https://github.com/fclairamb/solidping/commit/4d2f10bd7fa9ea1454f794a2e1e8d917c0f67e28))

## [0.49.1](https://github.com/fclairamb/solidping/compare/v0.49.0...v0.49.1) (2026-11-13)


### Bug Fixes

* **security:** linking a Telegram account now requires re-authentication, and secret headers are no longer forwarded on redirect downgrades or derived by JS checks ([#865](https://github.com/fclairamb/solidping/issues/865)) ([05a17b3](https://github.com/fclairamb/solidping/commit/05a17b36cf07230946fa880a4a1b9994d068831b))

## [0.49.0](https://github.com/fclairamb/solidping/compare/v0.48.0...v0.49.0) (2026-11-12)


### Features

* **checks:** email check now validates SPF/DKIM/DMARC and checks blocklists ([#854](https://github.com/fclairamb/solidping/issues/854)) ([25673c7](https://github.com/fclairamb/solidping/commit/25673c7225285d1f70cf69d0c820fc73ce139870))
* Slack DM contacts that can't be reached are now flagged, checks can be filtered by group, and the tlsedge log is quieter ([#860](https://github.com/fclairamb/solidping/issues/860)) ([8c8cda0](https://github.com/fclairamb/solidping/commit/8c8cda0f9d43cd6f451a345b095c3d33fa1aa07d))


### Maintenance

* **deps:** update module github.com/prometheus/common to v0.74.0 ([#856](https://github.com/fclairamb/solidping/issues/856)) ([6659341](https://github.com/fclairamb/solidping/commit/66593418dcfa38dbc7be83ac34dd9f1856ca565f))

## [0.48.0](https://github.com/fclairamb/solidping/compare/v0.47.0...v0.48.0) (2026-11-12)


### Features

* **notifications:** SMS Factor integration ([#846](https://github.com/fclairamb/solidping/issues/846)) ([1b68d2a](https://github.com/fclairamb/solidping/commit/1b68d2afe255d80ee015eb7afd71b62a4764601f))
* lease sizing, Telegram sign-in and four small fixes (2026-11-11 issues) ([#848](https://github.com/fclairamb/solidping/issues/848)) ([9972dde](https://github.com/fclairamb/solidping/commit/9972dde27b46766d436586eb286399931327d088))


### Bug Fixes

* **security:** require a verified email for GitLab sign-in and stop linking existing accounts by email ([#850](https://github.com/fclairamb/solidping/issues/850)) ([1a0cea9](https://github.com/fclairamb/solidping/commit/1a0cea99a5ed38f651962dcdd55362d7dab8c830))
* **security:** harden sealed secrets: bind them to their target, verify peer re-wraps, strict re-wrap keys, drop deleted regions' keys, cap the rewrap list, TLS-only agent server URL ([#840](https://github.com/fclairamb/solidping/issues/840), [#851](https://github.com/fclairamb/solidping/issues/851))
* **security:** keep secret inputs out of dash0 session replay, bind JS env and plugin configs, and mask secret headers on redirects ([#839](https://github.com/fclairamb/solidping/issues/839), [#851](https://github.com/fclairamb/solidping/issues/851))
* **deps:** update Go dependencies, including goja ([#842](https://github.com/fclairamb/solidping/issues/842), [#844](https://github.com/fclairamb/solidping/issues/844), [#847](https://github.com/fclairamb/solidping/issues/847))

## [0.47.0](https://github.com/fclairamb/solidping/compare/v0.46.0...v0.47.0) (2026-11-10)


### Features

* **sealing:** browser-sealed check secrets for private agents ([#834](https://github.com/fclairamb/solidping/issues/834)) ([00c376c](https://github.com/fclairamb/solidping/commit/00c376cbbbd8656664db5c2b4b16ae045932490a))
* **sealing:** peer re-wrap, solidping seal and sealed config-as-code ([#835](https://github.com/fclairamb/solidping/issues/835)) ([91c656a](https://github.com/fclairamb/solidping/commit/91c656a8d80c7ab29f6ccb922922226788a6f3a9))


### Bug Fixes

* **security:** trusted service binary and data folder paths, skip deleted orgs' SLO burn policies ([#833](https://github.com/fclairamb/solidping/issues/833)) ([5315038](https://github.com/fclairamb/solidping/commit/53150381bdb6895bcc2264e83cc68f1ae4b04509))
* **status:** mobile header truncation and dotted response-time chart ([#831](https://github.com/fclairamb/solidping/issues/831)) ([0c974de](https://github.com/fclairamb/solidping/commit/0c974de7bffc94ed0197b198606c34ab140c09b2))
* **ci:** leave the tag on HEAD out of the upgrade matrix ([#830](https://github.com/fclairamb/solidping/issues/830)) ([d333957](https://github.com/fclairamb/solidping/commit/d333957cc761c7ba04771a09826043231ecc054e))
* **deps:** update goja and posthog-go ([#836](https://github.com/fclairamb/solidping/issues/836), [#837](https://github.com/fclairamb/solidping/issues/837))

## [0.46.0](https://github.com/fclairamb/solidping/compare/v0.45.0...v0.46.0) (2026-11-10)


### Features

* **slack:** show check state, uptime and incident status in link unfurls ([#827](https://github.com/fclairamb/solidping/issues/827)) ([2362ca9](https://github.com/fclairamb/solidping/commit/2362ca921e7cdcc0c914661580fc5af1271cdfa7))

## [0.45.0](https://github.com/fclairamb/solidping/compare/v0.44.3...v0.45.0) (2026-11-09)


### Features

* **server:** run as a native service on every platform: Windows, no NSSM ([#802](https://github.com/fclairamb/solidping/issues/802)) ([c66c947](https://github.com/fclairamb/solidping/commit/c66c9474bee5ad93115a5a00b27b3f5ccfc7a2cf)), macOS launchd ([#811](https://github.com/fclairamb/solidping/issues/811)) ([c6612ea](https://github.com/fclairamb/solidping/commit/c6612eaf50c2106127581b35c2198270f03dfac8)) and Linux systemd ([#819](https://github.com/fclairamb/solidping/issues/819)) ([8a0cb2f](https://github.com/fclairamb/solidping/commit/8a0cb2fb56d474017bdb8c49a02cce98a3f77d57))
* **dashboard:** 24h / 7d / 30d availability window, saved per user ([#821](https://github.com/fclairamb/solidping/issues/821)) ([283a28e](https://github.com/fclairamb/solidping/commit/283a28e29a1c82acf96b23b48750e24ce17a4f6b))
* **dashboard:** glance strips, failed sign-in account names and quieter logs ([#824](https://github.com/fclairamb/solidping/issues/824)) ([659c52c](https://github.com/fclairamb/solidping/commit/659c52c6c90e5e7a4b5eb483f473869fa1cb0d87))
* **telegram:** explicit /support mode instead of capturing every message ([#820](https://github.com/fclairamb/solidping/issues/820)) ([571607e](https://github.com/fclairamb/solidping/commit/571607e68b4e3246d92c228105f317e0985ec29f))
* **mcp:** sharper tool descriptions ([#825](https://github.com/fclairamb/solidping/issues/825)) ([ca305f1](https://github.com/fclairamb/solidping/commit/ca305f112118a3b29e5ed675a3342e835803741e))


### Bug Fixes

* **auth:** admit by email address only when the email is verified ([#818](https://github.com/fclairamb/solidping/issues/818)) ([91992fe](https://github.com/fclairamb/solidping/commit/91992fe51818e6fdb76b3bab627acd6d99c15c68))
* **server:** refuse a pre-existing Windows service data folder others control ([#817](https://github.com/fclairamb/solidping/issues/817)) ([b1832b5](https://github.com/fclairamb/solidping/commit/b1832b5aa1ef2822781d4033c7756675c6eb7161))
* **oncall:** record on-call override changes in the audit log ([#816](https://github.com/fclairamb/solidping/issues/816)) ([4561f41](https://github.com/fclairamb/solidping/commit/4561f4126ad64c690e685affee181fc18622b442))
* serve robots.txt, indexable on solidping.io only ([#809](https://github.com/fclairamb/solidping/issues/809)) ([3512833](https://github.com/fclairamb/solidping/commit/351283309eb448241c39313758ecb4f62833f9ed))
* **vendorstatus:** drop datadog and atlassian from the catalog ([#814](https://github.com/fclairamb/solidping/issues/814)) ([d3397c5](https://github.com/fclairamb/solidping/commit/d3397c5974c178a7114438579b9b22fa6288f725))
* batch of production-log and Slack issues ([#808](https://github.com/fclairamb/solidping/issues/808)) ([580d09c](https://github.com/fclairamb/solidping/commit/580d09c7f1d0fe1a45b4b9b690b93ab091149d66))


### Dependencies

* **deps:** Go dependency updates: goja ([#800](https://github.com/fclairamb/solidping/issues/800), [#810](https://github.com/fclairamb/solidping/issues/810)), crewjam/saml v0.6.3 ([#807](https://github.com/fclairamb/solidping/issues/807)), go-mail v0.8.2 ([#812](https://github.com/fclairamb/solidping/issues/812)), aws-sdk-go-v2/credentials v1.20.17 ([#823](https://github.com/fclairamb/solidping/issues/823)) and non-major updates ([#806](https://github.com/fclairamb/solidping/issues/806), [#822](https://github.com/fclairamb/solidping/issues/822))

## [0.44.3](https://github.com/fclairamb/solidping/compare/v0.44.2...v0.44.3) (2026-11-07)


### Bug Fixes

* **notifications:** degraded incidents are now announced as degraded, not as outages ([#797](https://github.com/fclairamb/solidping/issues/797)) ([cf459a7](https://github.com/fclairamb/solidping/commit/cf459a739bee6cbea4bfe6b15dd73a8e32f33ae4))
* **deps:** dependency update (goja) ([#799](https://github.com/fclairamb/solidping/issues/799)) ([d745721](https://github.com/fclairamb/solidping/commit/d745721bab73fb944dae6dff1e2adddf2e7908c2))

## [0.44.2](https://github.com/fclairamb/solidping/compare/v0.44.1...v0.44.2) (2026-11-07)


### Bug Fixes

* **agent:** system agents no longer poll the worker-task routes ([#791](https://github.com/fclairamb/solidping/issues/791)) ([ca544c6](https://github.com/fclairamb/solidping/commit/ca544c6e97a26488fd1d0b1471c6dd4fb7fb1edc))
* **api:** cap and dedup the checkUid list filter of results and incidents ([#789](https://github.com/fclairamb/solidping/issues/789)) ([737fa55](https://github.com/fclairamb/solidping/commit/737fa553fe5a82bb191f95dc64853bca7af96a74))
* egress log level, sidebar deep link, plus specs ([#793](https://github.com/fclairamb/solidping/issues/793)) ([6150d11](https://github.com/fclairamb/solidping/commit/6150d11a6a8b91cdddad79b407956bea62f0ccc4))


### Dependencies

* **deps:** update react-i18next to v18, modernc.org/sqlite to v1.62.0 and goja to 7c0a2f7 ([#796](https://github.com/fclairamb/solidping/issues/796)) ([f3a8201](https://github.com/fclairamb/solidping/commit/f3a82017b4bdd080c8783714805721438416f0c6)), ([#795](https://github.com/fclairamb/solidping/issues/795)) ([c3af9f8](https://github.com/fclairamb/solidping/commit/c3af9f866dc60cf6d33acb525652b48816ae2563)), ([#794](https://github.com/fclairamb/solidping/issues/794)) ([2ef4652](https://github.com/fclairamb/solidping/commit/2ef465257436e108c24e3cd5fd07e47efa32aed2))

## [0.44.1](https://github.com/fclairamb/solidping/compare/v0.44.0...v0.44.1) (2026-11-07)


### Bug Fixes

* **security:** normalize trailing-dot custom status domains ([#778](https://github.com/fclairamb/solidping/issues/778)) ([8b2a7ca](https://github.com/fclairamb/solidping/commit/8b2a7ca1032536035e4432a70c448cdd0b5b87e3))
* **dash0:** keep valid sessions when a token refresh fails transiently ([#782](https://github.com/fclairamb/solidping/issues/782)) ([8e77846](https://github.com/fclairamb/solidping/commit/8e77846bfda81b544d2c5a9582162e2cf6877a5e))
* **slack:** resolve check and incident link unfurls ([#779](https://github.com/fclairamb/solidping/issues/779)) ([930f18e](https://github.com/fclairamb/solidping/commit/930f18e28e3b72c2ae57d1ae25ab26ae9883d5b7))
* **docs:** plain markdown for the API reference .md pages ([#784](https://github.com/fclairamb/solidping/issues/784)) ([3270ac6](https://github.com/fclairamb/solidping/commit/3270ac6a4396946bb5a9b2c4ebd7665d8b34365c))
* **deps:** update Go modules: crewjam/saml to v0.5.2 ([#786](https://github.com/fclairamb/solidping/issues/786)) ([9d370fe](https://github.com/fclairamb/solidping/commit/9d370fe283e7b92526002fd49910bb2717da1b1c)), posthog-go to v1.41.1 ([#775](https://github.com/fclairamb/solidping/issues/775), [#785](https://github.com/fclairamb/solidping/issues/785)) ([37ada84](https://github.com/fclairamb/solidping/commit/37ada84426db955734aba7a2e0ded6c7c209a508), [8684c71](https://github.com/fclairamb/solidping/commit/8684c71751bf99b0ffd6542c52c6d756408df713))

## [0.44.0](https://github.com/fclairamb/solidping/compare/v0.43.1...v0.44.0) (2026-11-05)


### Features

* close status page entries of deleted checks ([#764](https://github.com/fclairamb/solidping/issues/764)) ([a9618cf](https://github.com/fclairamb/solidping/commit/a9618cf6a924e54e9c2b2068fbfa237932357696))


### Bug Fixes

* **deps:** update go dependencies (non-major) ([#772](https://github.com/fclairamb/solidping/issues/772)) ([9b87c14](https://github.com/fclairamb/solidping/commit/9b87c14cf169c870bf8325c4d49b88dc7682c2ab))
* org identity on reload, canceled-request error reports, status page entries ([#763](https://github.com/fclairamb/solidping/issues/763)) ([cc36358](https://github.com/fclairamb/solidping/commit/cc36358f06a1c3776265462964ec8866bf9bfebb))
* **security:** cap bulk check UID list before dedup ([#760](https://github.com/fclairamb/solidping/issues/760)) ([4ceb286](https://github.com/fclairamb/solidping/commit/4ceb286e28b96bd68aa76852f7790d3ee441188c))
* **test:** loosen the timing bound of TestUniqueCheckUIDsIsLinear ([#767](https://github.com/fclairamb/solidping/issues/767)) ([4199cfa](https://github.com/fclairamb/solidping/commit/4199cfa35a027c311cee3e0e6c3edce884fdc463))

## [0.43.1](https://github.com/fclairamb/solidping/compare/v0.43.0...v0.43.1) (2026-11-05)


### Security

* **security:** harden the JS check sandbox (memory budget gaps and residuals, regexp time limit and call time, process isolation, parent decode budget, RegExp symbol methods budget), require re-authentication for Discord linking, cap invitations, validate crawl link schemes, restrict the subscriber list by role, invalidate reset links on password change and make TOTP codes single-use ([#735](https://github.com/fclairamb/solidping/issues/735), [#742](https://github.com/fclairamb/solidping/issues/742), [#749](https://github.com/fclairamb/solidping/issues/749))


### Bug Fixes

* **ai:** send DeepSeek's reasoning_content back on assistant turns ([#739](https://github.com/fclairamb/solidping/issues/739)) ([d62bfc6](https://github.com/fclairamb/solidping/commit/d62bfc6ca03dbbb5eee1f78cf9232dadab5aad55))
* **dash0:** email-scanner filter, non-admin crash, audit incident target ([#755](https://github.com/fclairamb/solidping/issues/755)) ([920d231](https://github.com/fclairamb/solidping/commit/920d231617180a8a613ebe1524b5a673cfe8d970))
* **reports:** point "Open dashboard" at the organization's dashboard ([#744](https://github.com/fclairamb/solidping/issues/744)) ([061eca0](https://github.com/fclairamb/solidping/commit/061eca0f99103d1b84e4d8273902e340d42f573a))
* **docs:** tour video under 500 KB ([#752](https://github.com/fclairamb/solidping/issues/752)) ([1cdcce4](https://github.com/fclairamb/solidping/commit/1cdcce42b1adcd87fc52060e857be91e764ffd4d))


### Dependencies

* update Go and frontend dependencies: goja, regexp2 v2.12.0, oapi-codegen v2.8.2, modernc.org/sqlite v1.61.1, @hookform/resolvers v7 and other non-major bumps ([#736](https://github.com/fclairamb/solidping/issues/736), [#756](https://github.com/fclairamb/solidping/issues/756), [#746](https://github.com/fclairamb/solidping/issues/746), [#747](https://github.com/fclairamb/solidping/issues/747), [#754](https://github.com/fclairamb/solidping/issues/754), [#753](https://github.com/fclairamb/solidping/issues/753), [#730](https://github.com/fclairamb/solidping/issues/730), [#750](https://github.com/fclairamb/solidping/issues/750), [#748](https://github.com/fclairamb/solidping/issues/748), [#751](https://github.com/fclairamb/solidping/issues/751), [#758](https://github.com/fclairamb/solidping/issues/758), [#737](https://github.com/fclairamb/solidping/issues/737), [#733](https://github.com/fclairamb/solidping/issues/733), [#732](https://github.com/fclairamb/solidping/issues/732))

## [0.43.0](https://github.com/fclairamb/solidping/compare/v0.42.1...v0.43.0) (2026-10-31)


### Features

* auto-create a personal org for new users, resume OAuth after org creation ([#716](https://github.com/fclairamb/solidping/issues/716)) ([2ae5575](https://github.com/fclairamb/solidping/commit/2ae5575dd6116c0c949f6b92298e1819426ef78a))


### Performance Improvements

* **dash0:** load only the active language's translations ([#729](https://github.com/fclairamb/solidping/issues/729)) ([406f211](https://github.com/fclairamb/solidping/commit/406f211df39ca734121784b85878402f13fa40bd))


### Security

* **auth:** limit sign-ups per client IP (unconfirmed per day, once a minute) ([#727](https://github.com/fclairamb/solidping/issues/727)) ([b2eb48f](https://github.com/fclairamb/solidping/commit/b2eb48f89210aa3ca65f96e87b36a9cadb70edc2))
* JS check memory budget, re-authentication for new sign-in factors ([#728](https://github.com/fclairamb/solidping/issues/728)) ([a78f954](https://github.com/fclairamb/solidping/commit/a78f954b1d1bb84bf2f8e122a94ff47c08daa2ea))
* bug-report budget for non-members, retention sparing crawl reports ([#715](https://github.com/fclairamb/solidping/issues/715)) ([d929999](https://github.com/fclairamb/solidping/commit/d92999976540fbc4d6eddfef7acde56200a760b7))


### Dependencies

* update Go dependencies: goja, prometheus/common v0.73.1, slack-go/slack v0.33.0 and other non-major bumps ([#720](https://github.com/fclairamb/solidping/issues/720), [#722](https://github.com/fclairamb/solidping/issues/722), [#724](https://github.com/fclairamb/solidping/issues/724), [#725](https://github.com/fclairamb/solidping/issues/725))

## [0.42.1](https://github.com/fclairamb/solidping/compare/v0.42.0...v0.42.1) (2026-10-30)


### Bug Fixes

* **checkicmp:** socket-open failure is an infrastructure error ([#712](https://github.com/fclairamb/solidping/issues/712)) ([208ff0a](https://github.com/fclairamb/solidping/commit/208ff0a5bb399a72e7d9a47fafe6f0bae15d2cbd))
* **dash0:** explain chart Full range switch and status page visibility hint ([#702](https://github.com/fclairamb/solidping/issues/702)) ([9c6141b](https://github.com/fclairamb/solidping/commit/9c6141bcf812d8a899f363585d7558fc29f4e73f))
* **deps:** update github.com/dop251/goja digest to 5f913d1 ([#697](https://github.com/fclairamb/solidping/issues/697)) ([146cb22](https://github.com/fclairamb/solidping/commit/146cb229df4be46881a29196729fabb00f5aa3f2))
* **deps:** update github.com/dop251/goja digest to 85be141 ([#706](https://github.com/fclairamb/solidping/issues/706)) ([c6abd8e](https://github.com/fclairamb/solidping/commit/c6abd8eda4e79cea9b5a20ea8edda0fa5d2c1c88))
* **deps:** update github.com/dop251/goja digest to d535508 ([#696](https://github.com/fclairamb/solidping/issues/696)) ([7529c15](https://github.com/fclairamb/solidping/commit/7529c157373b2c520d3e8198fe2363a99b524cdc))
* **deps:** update github.com/dop251/goja digest to f818168 ([#709](https://github.com/fclairamb/solidping/issues/709)) ([7d03f42](https://github.com/fclairamb/solidping/commit/7d03f4278b10ed8b50ef31421860580f749a3b27))
* **deps:** update go dependencies (non-major) ([#690](https://github.com/fclairamb/solidping/issues/690)) ([6de8ac7](https://github.com/fclairamb/solidping/commit/6de8ac704fbb1fe9f50dd164fa3efde691f8e725))
* **deps:** update go dependencies (non-major) ([#694](https://github.com/fclairamb/solidping/issues/694)) ([0838916](https://github.com/fclairamb/solidping/commit/0838916cf145732c1c5259a3721c51b146fd2296))
* **deps:** update go dependencies (non-major) ([#698](https://github.com/fclairamb/solidping/issues/698)) ([ea540e8](https://github.com/fclairamb/solidping/commit/ea540e891f8046d1246a9fb3f70083560431e629))
* **deps:** update go dependencies (non-major) to v0.37.2 ([#704](https://github.com/fclairamb/solidping/issues/704)) ([67da7f7](https://github.com/fclairamb/solidping/commit/67da7f7f05769cfcf38d271b1bc1fe12a5b881cf))
* **deps:** update module github.com/posthog/posthog-go to v1.39.0 ([#711](https://github.com/fclairamb/solidping/issues/711)) ([b2a7f2c](https://github.com/fclairamb/solidping/commit/b2a7f2c53864a57c751e0d78339e604fe0162c01))
* **deps:** update module github.com/prometheus/common to v0.73.0 ([#703](https://github.com/fclairamb/solidping/issues/703)) ([1ac4dc8](https://github.com/fclairamb/solidping/commit/1ac4dc89c45d34377cd4a22571f83cbcd88d5737))
* **deps:** update module github.com/slack-go/slack to v0.32.0 ([#707](https://github.com/fclairamb/solidping/issues/707)) ([74db3d2](https://github.com/fclairamb/solidping/commit/74db3d2cddaa7c3cf306aebea2b53df44fbfdddf))
* ICMP capability for workers, escalation targets on events, login bug report and degraded incident fixes ([#701](https://github.com/fclairamb/solidping/issues/701)) ([9613f98](https://github.com/fclairamb/solidping/commit/9613f98d88fad781e18ddd5712d7636723d0bdc4))
* **security:** device consent phishing guard and 2FA disable throttle ([#693](https://github.com/fclairamb/solidping/issues/693)) ([822186f](https://github.com/fclairamb/solidping/commit/822186ffea7f857d8e48854e58838f2237435735))
* **security:** instance-wide budget and retention for anonymous bug-report screenshots ([#708](https://github.com/fclairamb/solidping/issues/708)) ([2be7787](https://github.com/fclairamb/solidping/commit/2be778727ec8cac86b626445077c9e1b833b5164))
* **security:** PAT org binding, subscribe throttle, invite lookup, SNMP secret ([#699](https://github.com/fclairamb/solidping/issues/699)) ([cdf59bb](https://github.com/fclairamb/solidping/commit/cdf59bb6e934e1dbe185dc76d0e84834ca903341))
* **security:** scope on-call override deletion to its schedule and org ([#714](https://github.com/fclairamb/solidping/issues/714)) ([6708f03](https://github.com/fclairamb/solidping/commit/6708f03a864b0b754b2acc408f10841005ab0044))

## [0.42.0](https://github.com/fclairamb/solidping/compare/v0.41.0...v0.42.0) (2026-10-26)


### Features

* **ai:** hold auto-applied repairs to the previous version's hosts (+ scan specs) ([#663](https://github.com/fclairamb/solidping/issues/663)) ([37966e2](https://github.com/fclairamb/solidping/commit/37966e2dd1f044c70d52aefbcc4685357150b30f))
* **api:** cursors on the events and incidents APIs ([#640](https://github.com/fclairamb/solidping/issues/640)) ([bbd32b9](https://github.com/fclairamb/solidping/commit/bbd32b98625c84ada3c61bab9a66d88c669aec28))
* **auth:** ask the default admin for a real email on first login ([#673](https://github.com/fclairamb/solidping/issues/673)) ([e92e608](https://github.com/fclairamb/solidping/commit/e92e6082c15a79cb8198d0c403b7496a228e4f57))
* **checks:** offer to resolve open incidents when a check is disabled ([#648](https://github.com/fclairamb/solidping/issues/648)) ([9553cdc](https://github.com/fclairamb/solidping/commit/9553cdc3b46b449979bfcd4bb6d16f43e634bf2e))
* **dash0:** locate e2e and showcase elements by data-testid, with lint rules ([#672](https://github.com/fclairamb/solidping/issues/672)) ([1aceb52](https://github.com/fclairamb/solidping/commit/1aceb5279b67ab6f8abdb2b3f4d2a6247627d03f))
* **mcp:** bound tool string inputs and disclose side effects ([#644](https://github.com/fclairamb/solidping/issues/644)) ([22039c7](https://github.com/fclairamb/solidping/commit/22039c726eeb0e7e79ee3bd54e0548212e66fe54))
* **notifications:** ntfy notifications link to the incident ([#639](https://github.com/fclairamb/solidping/issues/639)) ([e466060](https://github.com/fclairamb/solidping/commit/e4660604b704abefb8adac37000849d0311358c5))


### Bug Fixes

* **ai:** hold AI loops to the check's hosts after a real-secrets run ([#646](https://github.com/fclairamb/solidping/issues/646)) ([7cf836d](https://github.com/fclairamb/solidping/commit/7cf836d2ad6b839ab48d29896c39865cfc32e7d8))
* **ai:** hold every scheduled `repair: auto` run to its granted hosts ([#683](https://github.com/fclairamb/solidping/issues/683)) ([ae9d0ef](https://github.com/fclairamb/solidping/commit/ae9d0ef52afb28fa45da90e84e3530995608e7bc))
* **ai:** hold the repair: auto host grant when the script or env holds a reference ([#678](https://github.com/fclairamb/solidping/issues/678)) ([de4e718](https://github.com/fclairamb/solidping/commit/de4e718f3421fe33aa6d4be0234b83ace8bb5b1b))
* **auth:** redirect provider logins with an unknown org to the login page instead of raw JSON ([#676](https://github.com/fclairamb/solidping/issues/676)) ([6c4b4fd](https://github.com/fclairamb/solidping/commit/6c4b4fd141dc31fcec02118b9cc154178e621a07))
* custom-domain status assets, CSS sample, incident header, check scroll ([#689](https://github.com/fclairamb/solidping/issues/689)) ([cdd89e0](https://github.com/fclairamb/solidping/commit/cdd89e036cd01a797c9c69ea0ad8af55091a0b70))
* dashboard down count, mobile event log, browser retry, async report test send ([#680](https://github.com/fclairamb/solidping/issues/680)) ([f53c99b](https://github.com/fclairamb/solidping/commit/f53c99ba85abac3816a4f801f378501be1683017))
* **jobs:** retry a due job promptly when its claim rolls back ([#674](https://github.com/fclairamb/solidping/issues/674)) ([f0edadd](https://github.com/fclairamb/solidping/commit/f0edadd6c858c1fe56a72f2847c1818adfa5fcc0))
* **log:** drop error=&lt;nil&gt; from successful HTTP request logs ([#664](https://github.com/fclairamb/solidping/issues/664)) ([4579f59](https://github.com/fclairamb/solidping/commit/4579f5908867ce2119f2bb4ed430898fe170d712))
* **deps:** update Go dependencies (goja, clickhouse-go v2.50.0, gosnmp v1.47.0, oapi-codegen v2.8.1, ojg v1.28.8, posthog-go v1.36.2 and the non-major group) ([#654](https://github.com/fclairamb/solidping/issues/654), [#685](https://github.com/fclairamb/solidping/issues/685), [#668](https://github.com/fclairamb/solidping/issues/668), [#651](https://github.com/fclairamb/solidping/issues/651), [#652](https://github.com/fclairamb/solidping/issues/652), [#687](https://github.com/fclairamb/solidping/issues/687), [#638](https://github.com/fclairamb/solidping/issues/638), [#649](https://github.com/fclairamb/solidping/issues/649), [#656](https://github.com/fclairamb/solidping/issues/656), [#688](https://github.com/fclairamb/solidping/issues/688), [#659](https://github.com/fclairamb/solidping/issues/659), [#661](https://github.com/fclairamb/solidping/issues/661), [#675](https://github.com/fclairamb/solidping/issues/675), [#650](https://github.com/fclairamb/solidping/issues/650)) ([70d3bfb](https://github.com/fclairamb/solidping/commit/70d3bfb565952a142574b2e607948799a2875b54), [8186068](https://github.com/fclairamb/solidping/commit/8186068842a7d57a93f4c00021939ce4e5892313), [e536f52](https://github.com/fclairamb/solidping/commit/e536f5242f867c4c4437917388ec88501c23d912), [bd93ee7](https://github.com/fclairamb/solidping/commit/bd93ee703d36529900d518e9360aef3f73f794c5), [0d7366c](https://github.com/fclairamb/solidping/commit/0d7366cd32695e89bd5ba24cd1a3921f7a045ac2), [4774086](https://github.com/fclairamb/solidping/commit/4774086e88873ffe24d2e83597d04dfa5e2b9ac7), [b8453fb](https://github.com/fclairamb/solidping/commit/b8453fbeec5031d9b3703d50693afc2a0244b3a9), [296ecdf](https://github.com/fclairamb/solidping/commit/296ecdf9dc39d4770ca70df51aafaed9ee9bc766), [9aef341](https://github.com/fclairamb/solidping/commit/9aef341b69dff34ac502fe9334215e6003e6426e), [dbced61](https://github.com/fclairamb/solidping/commit/dbced61fa6bbc73d16e49910df9d5401266f132f), [575e17f](https://github.com/fclairamb/solidping/commit/575e17f33745e860c568e9b5415a0901cbf424f6), [aa91cb6](https://github.com/fclairamb/solidping/commit/aa91cb6f0221d9ab4b2482ac0428851840ad2478), [5666052](https://github.com/fclairamb/solidping/commit/566605200b471d2452f6c8b2f00ac8b2241f0e7f), [fb01ef8](https://github.com/fclairamb/solidping/commit/fb01ef8b0b9e5257abfacc67b6aba1b50ee21d5b))

## [0.41.0](https://github.com/fclairamb/solidping/compare/v0.40.1...v0.41.0) (2026-10-22)


### Features

* **email:** emails are calmer and say why a check is down ([#623](https://github.com/fclairamb/solidping/issues/623)) ([8dd68d3](https://github.com/fclairamb/solidping/commit/8dd68d33c3a239f98a28ffc81da4b487504b83d0))
* **private locations:** crawl and network discovery now run from a private location (an org agent). The agent opts in to discovery with `SP_AGENT_DISCOVERY_ENABLED` and `SP_AGENT_DISCOVERY_CIDRS`, scans of a private location need an admin of the org, and a new entitlement `discovery_agent_addresses_per_day` caps the addresses scanned per day (65 536 on SaaS, unlimited when self-hosted). An org runs one scan at a time. A crawl in flight during the upgrade restarts from scratch, and a crawl that uses `${param:}` ends in an error on a private location. ([#633](https://github.com/fclairamb/solidping/issues/633)) ([062fd99](https://github.com/fclairamb/solidping/commit/062fd99431deb8f9621a23561d361268e2a56a46))


### Bug Fixes

* **aichecks:** when the AI writes or repairs a check, a script that holds real secrets can only reach the hosts it is allowed to, checked when it connects. Before, only the text of the script was checked, so a URL built at run time could send a secret to another host. A script that uses `browser.*` or `solidping.*` while it holds secrets is refused. ([#631](https://github.com/fclairamb/solidping/issues/631)) ([c09fdd1](https://github.com/fclairamb/solidping/commit/c09fdd1c1701fbb97c8fea6fd17cc13214f54c34))
* **dash0:** drag-to-zoom on the Timing chart ([#617](https://github.com/fclairamb/solidping/issues/617)) ([931816c](https://github.com/fclairamb/solidping/commit/931816c816e9bf466d250b14eaf33b0c3a7e573f))
* **email:** the usage-cap email links to the platform upgrade page, not billing ([#632](https://github.com/fclairamb/solidping/issues/632)) ([abf3a68](https://github.com/fclairamb/solidping/commit/abf3a68b13ec65828d1216408c458a62873e70b5))
* **status-pages:** a grouped check's entry closes when it recovers ([#615](https://github.com/fclairamb/solidping/issues/615)) ([d4d9b21](https://github.com/fclairamb/solidping/commit/d4d9b212cbd624d74fd748fc00184cf9de6b83bf))
* **checkdns:** the DNS checker test no longer depends on a real resolver ([#630](https://github.com/fclairamb/solidping/issues/630)) ([cca1d88](https://github.com/fclairamb/solidping/commit/cca1d88933f5e48d8d493f0fd4dc717bceb6c5d5))
* **deps:** dependency updates: anthropic-sdk-go v2 ([#628](https://github.com/fclairamb/solidping/issues/628)), embedded-postgres v2 ([#614](https://github.com/fclairamb/solidping/issues/614)), a2a-go v2.7.0 ([#625](https://github.com/fclairamb/solidping/issues/625)), goja ([#619](https://github.com/fclairamb/solidping/issues/619), [#626](https://github.com/fclairamb/solidping/issues/626), [#637](https://github.com/fclairamb/solidping/issues/637)) and non-major Go modules ([#622](https://github.com/fclairamb/solidping/issues/622), [#627](https://github.com/fclairamb/solidping/issues/627), [#635](https://github.com/fclairamb/solidping/issues/635))

## [0.40.1](https://github.com/fclairamb/solidping/compare/v0.40.0...v0.40.1) (2026-10-19)


### Bug Fixes

* **checkworker:** checks with a long period are no longer starved by the rate limiter and run on schedule again ([#609](https://github.com/fclairamb/solidping/issues/609)) ([3295a20](https://github.com/fclairamb/solidping/commit/3295a20e7e7849184bda776191b1fe890be087a3))
* **dash0:** the HTTP timing chart now has a legend, a dark tooltip in dark mode and a single Response time | Timing switch, and every chart toggle is one segmented control with the selected option in blue ([#611](https://github.com/fclairamb/solidping/issues/611)) ([c5264d2](https://github.com/fclairamb/solidping/commit/c5264d2cb0f2865c60d78e3cddca3e694adc4067))
* **notifications:** an AI agent (A2A) whose card or reply is larger than 1 MiB is now refused instead of being read into memory ([#608](https://github.com/fclairamb/solidping/issues/608)) ([a0cbe75](https://github.com/fclairamb/solidping/commit/a0cbe75a8064c8572b17bb3769eb17e624dc49a8))
* **deps:** dependency updates: @hookform/resolvers v6 ([#610](https://github.com/fclairamb/solidping/issues/610)), embedded-postgres v2 ([#613](https://github.com/fclairamb/solidping/issues/613)), golang-ical v0.3.8 ([#605](https://github.com/fclairamb/solidping/issues/605)) and non-major Go modules ([#612](https://github.com/fclairamb/solidping/issues/612))

## [0.40.0](https://github.com/fclairamb/solidping/compare/v0.39.0...v0.40.0) (2026-10-18)


### Features

* **dash0:** the dashboard gets tonal gradients, a middle ground between the flat and the shiny look ([#603](https://github.com/fclairamb/solidping/issues/603)) ([741d8d7](https://github.com/fclairamb/solidping/commit/741d8d7e4b5c0b8272839994ed0988c126306c39))
* **docs:** the docs site is redesigned to match www.solidping.io ([#599](https://github.com/fclairamb/solidping/issues/599)) ([660deb7](https://github.com/fclairamb/solidping/commit/660deb7bdb67ea4827290df92db141d7f248516e))


### Bug Fixes

* **dash0:** the invite button now sits in the organization header ([#601](https://github.com/fclairamb/solidping/issues/601)) ([fb0e5bf](https://github.com/fclairamb/solidping/commit/fb0e5bf2483b84d56d8b41c9e6c9638398aa7775))
* **dash0:** fix a flaky checklist e2e test: it now waits for the dismissal request to finish before reloading ([#604](https://github.com/fclairamb/solidping/issues/604)) ([10e8b4e](https://github.com/fclairamb/solidping/commit/10e8b4eab8a63fddd26c7bf46c6ddffe3b74de4c))

## [0.39.0](https://github.com/fclairamb/solidping/compare/v0.38.6...v0.39.0) (2026-10-18)


### Features

* A2A notification channel so AI agents can receive alerts ([#596](https://github.com/fclairamb/solidping/issues/596)) ([2f55dc3](https://github.com/fclairamb/solidping/commit/2f55dc322bacf7ffa1a1010eed1828c9b6facad4))
* **dash0:** calmer, flatter and phone-friendly dashboard UI ([#582](https://github.com/fclairamb/solidping/issues/582)) ([ce933cc](https://github.com/fclairamb/solidping/commit/ce933cc2812be4980373e272f3c758303997f4ec))
* vendor status check, SMS/voice quotas, upgrade-path CI and flaky test fixes ([#591](https://github.com/fclairamb/solidping/issues/591)) ([1a392ec](https://github.com/fclairamb/solidping/commit/1a392ec733ed9ee288005832c05811a9e799851e))


### Bug Fixes

* **checks:** build the postgres check connection from an explicit pq.Config ([#584](https://github.com/fclairamb/solidping/issues/584)) ([a4b394a](https://github.com/fclairamb/solidping/commit/a4b394ae7541f703783337e5dd87bdb2f354346c))
* **showcase:** film a single region, as a plain docker run shows ([#595](https://github.com/fclairamb/solidping/issues/595)) ([a443442](https://github.com/fclairamb/solidping/commit/a44344284c6595455cda9363e1227e2b890d0e85))
* **deps:** update goja, koanf to v2.4.1, posthog-go to v1.35.1 and golang.org/x/mod to v0.42.0 ([#578](https://github.com/fclairamb/solidping/issues/578), [#583](https://github.com/fclairamb/solidping/issues/583), [#586](https://github.com/fclairamb/solidping/issues/586), [#590](https://github.com/fclairamb/solidping/issues/590), [#594](https://github.com/fclairamb/solidping/issues/594), [#597](https://github.com/fclairamb/solidping/issues/597), [#598](https://github.com/fclairamb/solidping/issues/598))

## [0.38.6](https://github.com/fclairamb/solidping/compare/v0.38.5...v0.38.6) (2026-10-16)


### ⚠ BREAKING CHANGES

This release fixes security issues, and some fixes change behaviour. Check these before you upgrade ([#572](https://github.com/fclairamb/solidping/issues/572)) ([d67afc2](https://github.com/fclairamb/solidping/commit/d67afc28bc7343b505c5d351b155b800e59c0031)):

* **checks:** `${env:NAME}` references stop resolving until `NAME` is listed in `SP_CHECK_ENV_ALLOWLIST`, on the server and on each private agent. The list is empty by default.
* **slack:** An HTTP-mode Slack install needs `SP_SLACK_SIGNING_SECRET`. Socket Mode does not.
* **auth:** A multi-tenant Microsoft app registration must add the `email` and `xms_edov` optional ID token claims.
* **kubernetes:** Connections that use `exec`, `auth-provider` or file references stop working. `inCluster` needs `SP_K8S_ALLOW_IN_CLUSTER=true`.
* **mysql:** The username, password and database name can no longer contain `@ / ( ) ? & :`. Use a reference instead.
* **auth:** An existing account must sign in before accepting an invitation. MCP OAuth tokens and scoped PATs get 401 on the REST API.
* **discovery:** Under an enforcing egress policy (SaaS by default), `lan` discovery is refused, and so is `container` discovery on SaaS shared nodes.


### Features

* **deploy:** **SolidPing can be deployed on Railway.** A new installation page covers the dashboard, the CLI and the switch to PostgreSQL. `deploy/railway/` has the same setup as Railway Infrastructure as Code: one service, a volume at `/data` and a health check. ([#576](https://github.com/fclairamb/solidping/issues/576)) ([e65fb7b](https://github.com/fclairamb/solidping/commit/e65fb7b8550e9e307e8bddc7bede018236e4559e))
* **release:** **Builds for linux/riscv64.** The server and `sp` binaries ship as `solidping-linux-riscv64.gz` and `sp-linux-riscv64.gz`, and both Docker images are built for amd64, arm64 and riscv64. ([#573](https://github.com/fclairamb/solidping/issues/573)) ([247e388](https://github.com/fclairamb/solidping/commit/247e388a54916941dabd8522a9fa77481c0df56b))


### Bug Fixes

* **auth:** **Sign-in tokens can no longer be used as access tokens.** Each token is signed with a key for its purpose, so the passkey login session and the 2FA temporary token are refused as access tokens. ([#572](https://github.com/fclairamb/solidping/issues/572)) ([d67afc2](https://github.com/fclairamb/solidping/commit/d67afc28bc7343b505c5d351b155b800e59c0031))
* **auth:** **Accepting an invitation for an existing account requires being signed in as that account.** The API answers 401 `INVITE_LOGIN_REQUIRED` or 403 `INVITE_EMAIL_MISMATCH`. ([#572](https://github.com/fclairamb/solidping/issues/572)) ([d67afc2](https://github.com/fclairamb/solidping/commit/d67afc28bc7343b505c5d351b155b800e59c0031))
* **auth:** **Microsoft sign-in no longer links or creates an account from an unverified email.** On a multi-tenant app, the email is trusted only when the ID token carries `xms_edov`. ([#572](https://github.com/fclairamb/solidping/issues/572)) ([d67afc2](https://github.com/fclairamb/solidping/commit/d67afc28bc7343b505c5d351b155b800e59c0031))
* **auth:** **The TOTP code is asked on every SSO and OAuth sign-in.** The 2FA, password reset and change password attempt counters are now atomic, and a revoked or expired PAT leaves the cache on every replica. MCP OAuth tokens and scoped PATs are refused on the REST API, the realtime WebSocket and the OAuth consent screen. ([#572](https://github.com/fclairamb/solidping/issues/572)) ([d67afc2](https://github.com/fclairamb/solidping/commit/d67afc28bc7343b505c5d351b155b800e59c0031))
* **checks:** **Checks and connections can no longer read server secrets or files.** `${env:}` only resolves names listed in `SP_CHECK_ENV_ALLOWLIST`, both when a check is saved and when it runs. Kubernetes connections refuse `exec` and `auth-provider` kubeconfigs and file references. The MySQL check sets `AllowAllFiles=false` and dials through the egress guard. ([#572](https://github.com/fclairamb/solidping/issues/572)) ([d67afc2](https://github.com/fclairamb/solidping/commit/d67afc28bc7343b505c5d351b155b800e59c0031))
* **egress:** **More outbound requests go through the egress guard.** This covers status page subscriber and publication webhooks, JS `docker` sub-checks (which also obey the SaaS docker gate), and LAN, container and Kubernetes discovery. Refused discovery types are hidden. Subscriber webhooks follow `SP_EGRESS_ALLOW_PRIVATE`, so self-hosted instances accept private endpoints. ([#572](https://github.com/fclairamb/solidping/issues/572)) ([d67afc2](https://github.com/fclairamb/solidping/commit/d67afc28bc7343b505c5d351b155b800e59c0031))
* **status-pages:** **A status page component can only be changed through its own section.** Before, another org's components could be updated or deleted. ([#572](https://github.com/fclairamb/solidping/issues/572)) ([d67afc2](https://github.com/fclairamb/solidping/commit/d67afc28bc7343b505c5d351b155b800e59c0031))
* **slack:** **Slack endpoints refuse every request when no signing secret is set.** `response_url` must be on `hooks.slack.com`, and request bodies are capped at 1 MiB. ([#572](https://github.com/fclairamb/solidping/issues/572)) ([d67afc2](https://github.com/fclairamb/solidping/commit/d67afc28bc7343b505c5d351b155b800e59c0031))
* **incidents:** **No degraded alert right after an outage recovers.** The 60-probe window still held the outage's own failures, so a `[DEGRADED]` email followed the recovery a minute later. The window now starts when the last incident resolved. The email also says "80.0% available" instead of a bare percentage that read like a failure rate. ([#577](https://github.com/fclairamb/solidping/issues/577)) ([c8a2dd2](https://github.com/fclairamb/solidping/commit/c8a2dd2fe3a67c54c149490d20ee7601d8476dff))
* **sms:** **OVH SMS delivery receipts are accepted.** Unless `SP_SMS_OVH_DLR_TOKEN` was set, the callback URL registered with OVH and the token the server checked never matched, so every receipt got a 404. The URL also pointed at `http://localhost:4000` unless the base URL was in the YAML file. ([#572](https://github.com/fclairamb/solidping/issues/572)) ([d67afc2](https://github.com/fclairamb/solidping/commit/d67afc28bc7343b505c5d351b155b800e59c0031))
* **config:** **`SP_SERVER_CHECK_WORKER_NB` and `SP_SERVER_JOB_WORKER_NB` take effect.** They were ignored. ([#572](https://github.com/fclairamb/solidping/issues/572)) ([d67afc2](https://github.com/fclairamb/solidping/commit/d67afc28bc7343b505c5d351b155b800e59c0031))
* **deps:** Go dependency updates: `kin-openapi` 0.149.0 (CVE-2026-100347), `quic-go` 0.64.0, `anthropic-sdk-go` 1.82.0, `gookit/color` 1.6.3, `goja` and other non-major updates. ([#561](https://github.com/fclairamb/solidping/issues/561), [#564](https://github.com/fclairamb/solidping/issues/564), [#566](https://github.com/fclairamb/solidping/issues/566), [#567](https://github.com/fclairamb/solidping/issues/567), [#568](https://github.com/fclairamb/solidping/issues/568), [#569](https://github.com/fclairamb/solidping/issues/569), [#571](https://github.com/fclairamb/solidping/issues/571))

## [0.38.5](https://github.com/fclairamb/solidping/compare/v0.38.4...v0.38.5) (2026-10-14)


### Bug Fixes

* **db:** **Servers upgraded from 0.38.1, 0.38.2 or 0.38.3 start again.** 0.38.4 changed a database migration that had already shipped, so the server refused to start on those databases with "migration 027_v0_39_0 migration content changed after it was applied". 0.38.5 starts on every database: a 0.38.1 to 0.38.3 database gets the incident reminder and "Run now" columns, and one that already ran 0.38.4 is left as is. If you are stuck on a crashing 0.38.4, upgrade to 0.38.5. There is nothing else to do. ([#558](https://github.com/fclairamb/solidping/issues/558)) ([763c9e5](https://github.com/fclairamb/solidping/commit/763c9e570405b7f0a049d7d41b130dee2e6ca1bb))

## [0.38.4](https://github.com/fclairamb/solidping/compare/v0.38.3...v0.38.4) (2026-10-14)


### Features

* **http:** **HTTP results split the response time into DNS, connect, TLS, server and download time.** The result page shows a Timing card, and the check page has a Timing chart next to the response time. Each probe now opens a new connection, so a check that runs more often than every 90 s now counts connect and TLS time in its response time. The new metrics are `dns_time_ms`, `connect_time_ms`, `tls_time_ms`, `ttfb_time_ms`, `download_time_ms` and `redirect_time_ms`. ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **http:** **HTTP checks can test response headers with equals, contains, absent and other operators.** The new `headerAssertions` takes the same operators as body assertions, plus `exists` and `not_exists`. Rules like "`X-Powered-By` must not be sent" or "`Cache-Control` must not contain `no-store`" are now possible. The check form has a new "Header assertions" section, and `headers_pattern` keeps working. ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **http:** **An HTTP check can test where its redirects end up.** Set `expectedFinalUrl`, and the check goes down when the final URL is different, for example a login or parking page. The comparison ignores the case of the scheme and host, default ports and the fragment. The failure output includes `final_url`. ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **dash0:** **An HTTP check can be copied as a cURL command.** "Copy as cURL" is in the check page menu and on the incident page. The command has the method, headers, body, redirects, TLS verification, HTTP version and timeout. Secrets are never included: basic auth becomes `$SOLIDPING_BASIC_AUTH`, and a comment line says when secret headers were left out. ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **checks:** **Checks can send a new value on every run to get past a CDN cache.** `${var:timestamp}`, `${var:iso8601}`, `${var:uuid}` and `${var:random}` work anywhere `${env:...}` does, for example `?cb=${var:timestamp}`. Within one run, each name keeps the same value. The URL stored in a result now keeps `${param:...}` references instead of the secret values. ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **icmp:** **An ICMP check can go down on packet loss or a slow round trip.** Set `max_packet_loss_percent` or `max_avg_rtt_ms`. Before, one reply out of five kept the check up. The incident gives the reason, for example `packet loss 40% > 20%`. ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **notifications:** **Incident notifications say which regions see the failure.** Alerts include "Failing from: Europe West, US East (2 of 3 regions)", and resolved alerts include "Failed from: ...". The webhook payload has a new `incident.regions` with `failingRegions` (slugs), `regionCount` and `failQuorum`. It is recorded when the incident opens and updated when it escalates. ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **incidents:** **Open incidents that nobody has acknowledged can send reminders.** Set an interval from 15 min to 24 h on the check (`reminderIntervalSeconds`) or as an organization default. The check's channels then get `incident.reminder`: "Still down after 1 h 15 min, not acknowledged (reminder 3)". Reminders are off by default and stop on ack, snooze or resolve. Twilio and PagerDuty channels never get them. ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **mcp:** **The MCP server lists 23 tools by default instead of 46.** Tools are grouped in toolsets. `core` and `statuspages` are listed by default, and `admin` (integrations and maintenance windows) must be requested. Add `?toolsets=all` to the endpoint URL to list them all, or use `SP_MCP_TOOLSETS` or `--toolsets` with stdio. The 19 replaced tool names still work and are listed with `toolsets=legacy`. ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **helm:** **The Helm chart can run SolidPing on PostgreSQL through CloudNativePG.** Set `database.cnpg.enabled=true` to create a CNPG `Cluster` and read the connection string from its secret. The cluster survives `helm uninstall`. SQLite stays the default, so existing installs are not moved on upgrade. The Kubernetes install page now documents the chart. ([#544](https://github.com/fclairamb/solidping/issues/544)) ([30218d5](https://github.com/fclairamb/solidping/commit/30218d5df23306f6638ea744cad959e0b091f725))


### Bug Fixes

* **discord:** **Discord buttons work when the bot has no Interactions Endpoint URL.** Acknowledge, I'm unavailable and Escalate failed with "The bot did not respond quick enough", and nothing showed in the logs. Discord sends the button press over the Gateway in that case, and SolidPing ignored it. It now answers it like the HTTPS endpoint does, so the endpoint URL is optional when the Gateway is on. ([#557](https://github.com/fclairamb/solidping/issues/557)) ([3b5937f](https://github.com/fclairamb/solidping/commit/3b5937ffaa784de33e4d7381b622e500b71e069a))
* **http:** **An HTTP check with no expected status passes on any 2xx, not only 200.** Healthy endpoints answering 201, 202 or 204 showed as down. Existing checks change too. To keep the old behaviour, set `expectedStatusCodes: ["200"]`. ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **db:** **A first start that was interrupted no longer leaves a database that never starts again.** Stopping a container during its first start could end with `no such column: organization.default_escalation_policy_uid` on every boot. A failed or interrupted migration now stays pending and runs again. On SQLite, the first boot builds the database in a temporary file and renames it when done, and each upgrade first saves a backup (`solidping.db.pre-<migration>.bak`) when there is room on disk. ([#549](https://github.com/fclairamb/solidping/issues/549)) ([c7479ed](https://github.com/fclairamb/solidping/commit/c7479ed359f003f2255740871c287a7465174c56))
* **webpush:** **Push notifications keep working after the first restart.** On a fresh install, the push key served during the first run was never stored, so the first restart made a new one and every browser subscribed in between stopped receiving pushes. The key is now stored before it is used. A browser hit by this can turn push off and on again. ([#539](https://github.com/fclairamb/solidping/issues/539)) ([caf64b4](https://github.com/fclairamb/solidping/commit/caf64b49e6d88ec12abff7946946f256108b524d))
* **server:** **HEAD requests get the same answer as GET.** Every route answered `405 Method Not Allowed` to HEAD, so external uptime monitors that probe with HEAD saw SolidPing status pages as down. ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **checks:** **Run now during a run in progress now gives a result.** The request was dropped and the region reported `running`, so with a 1 h period the dashboard waited forever. The region now answers `queued` and runs again as soon as the current run ends. Editing a check while it runs no longer loses that run's result. ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **server:** **A fresh instance idles at about 30 MiB of its own memory instead of 140.** The seeded admin password was hashed with 64 MiB argon2id, and that memory stayed resident for minutes. Every login did the same. Measured on linux/arm64, RssAnon went from 141 to 31 MiB 60 s after first boot, and from 207 to 26 MiB 10 s after a login. The browser sample checks are now created disabled, and a Linux host with 2 GiB of RAM or less and no cgroup limit gets half its RAM as the soft memory cap (`SP_RUNTIME_AUTO_MEMORY_LIMIT=false` turns this off). ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **auth:** **On a host with 2 GiB of memory or less, password hashing uses the OWASP minimum argon2id profile.** A login now allocates 19 MiB instead of 64 MiB (`m=19456 t=2 p=1`). This applies only to single-process installs (`SP_NODE_ROLE=all`) where no argon2 cost is set. Existing hashes are converted at the next login. `SP_AUTH_PASSWORD_ARGON2_AUTO_PROFILE=false` keeps 64 MiB. ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **onboarding:** **A fresh install seeds 11 sample checks that work, instead of about 75.** Most samples targeted services nobody runs locally (databases, message brokers, game servers, test FTP servers), so about half of them were down and the first dashboard was red. The 11 seeded checks are HTTP, DNS, SSL and TCP checks against public services. Every sample is still in the create-check picker, and test and demo modes seed them all. ([#537](https://github.com/fclairamb/solidping/issues/537)) ([262c2cc](https://github.com/fclairamb/solidping/commit/262c2cc6f5e81175d44c4b7640b8d52cf90be6a1))
* **logs:** **Logs pick a readable format on their own.** The new default format, `auto`, gives JSON on Kubernetes, colored output in a terminal or in a container, and plain text otherwise. `SP_LOG_FORMAT=json`, `text` or `pretty` still wins. The colored format has a timestamp and keeps attributes in a stable order. `NO_COLOR` and `FORCE_COLOR` are honored. `LOG_LEVEL` is no longer reset to info once the configuration loads. ([#536](https://github.com/fclairamb/solidping/issues/536)) ([4c13730](https://github.com/fclairamb/solidping/commit/4c137308142a1b39ee612081231f9cc380325a16))
* **logs:** **A fresh server prints a few lines at startup and the URL to open.** It used to print 541 lines in its first minute and never said where to go. Check runs are DEBUG now. An INFO line is written when a check goes down, comes back up, warns or goes stale, and names the check. Workers and sample seeding print one line each. ([#538](https://github.com/fclairamb/solidping/issues/538)) ([bbe682a](https://github.com/fclairamb/solidping/commit/bbe682a33c6805691001abf9294f638d48fad7ec))
* **logs:** **A fresh start no longer warns about normal things.** The SQL errors on a missing table, the worker hostname, the retention setting, Sentry and Redis warnings are gone or moved to DEBUG. The metrics endpoint gets one line instead of two that contradicted each other. A fresh start now prints one WARN: credentials encryption is disabled. ([#539](https://github.com/fclairamb/solidping/issues/539)) ([caf64b4](https://github.com/fclairamb/solidping/commit/caf64b49e6d88ec12abff7946946f256108b524d))
* **auth:** **Signing in on the demo org no longer files a join request.** A visitor who signed up from the live demo was told "A join request was sent to its admins", and nobody ever answered it. Sign-ins on the demo org, and on the `default` org in SaaS mode, now land on the create-your-org screen. On self-hosted installs, sign-ins on the `default` org still send join requests to its admins. ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **dash0:** **A first-time visitor is no longer told their session expired.** Opening `/` or `/d/` in a fresh browser showed "Your session has expired. Please log in again." The visitor now lands on the sign-in page with no banner. An expired or revoked session still shows it. ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **onboarding:** **The first check is no longer pre-filled with your mail provider.** The empty dashboard suggests your email domain as the first URL to monitor, and skips free webmail. The skip list only had `.com` names, so a `gmx.de`, `yahoo.fr` or `orange.fr` address got its mail provider suggested. Country variants and national providers are now skipped too. ([#532](https://github.com/fclairamb/solidping/issues/532)) ([b3e6672](https://github.com/fclairamb/solidping/commit/b3e6672906e87b46345cd37a5b1520cb940a93d1))
* **webhooks:** **Webhook signing secrets work as is with the official Standard Webhooks libraries.** New secrets are `whsec_` followed by standard base64 with padding. The dashboard and API show older secrets in the same form. It is the same key, so receivers that already verify keep working and nothing needs rotating. A pasted secret that is not valid base64 now gets a 400 on create and update. ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **config:** **`SP_AUDIT_RETENTION_DAYS=0` keeps audit events forever, as documented.** The value 0 was ignored, and the cleanup still deleted events older than 365 days. 0 now means "keep forever" in the env variable, in `config.yml` and in the `audit.retention_days` server parameter. ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **helm:** **Uploaded files survive a pod restart on PostgreSQL.** With `database.type=postgres`, `/data` was not mounted, so logos, status page assets and screenshots were lost on every restart. `/data` is now mounted whatever the database. ([#544](https://github.com/fclairamb/solidping/issues/544)) ([30218d5](https://github.com/fclairamb/solidping/commit/30218d5df23306f6638ea744cad959e0b091f725))
* **dash0:** **Toasts no longer cover the Run now, Disable and Edit buttons on a check page.** After you created a check, the "Not on any status page yet" toast sat over these buttons. It is now a hint inside the check page, with its "Publish it" action. All toasts now start below the page header. ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **dash0:** **Region events name the region.** On the Events page, `region.offline` and `region.recovered` had an empty detail. They now show the region name. ([#552](https://github.com/fclairamb/solidping/issues/552)) ([f3ac93e](https://github.com/fclairamb/solidping/commit/f3ac93e2876ed0ddf1a025f5ff2078a4642a36a7))
* **dash0:** **Page titles stay readable on a phone.** On narrow screens, the header buttons squeezed the title to one word per line, for example on SLOs and Escalation policies. The buttons now wrap below the title. ([#553](https://github.com/fclairamb/solidping/issues/553)) ([01d1c95](https://github.com/fclairamb/solidping/commit/01d1c954bf7b381f7fb0d67c1102579853d06e5c))
* **dash0:** **The status page editor works on a phone.** Section headers and resource rows wrap instead of overflowing. ([#554](https://github.com/fclairamb/solidping/issues/554)) ([fb53d50](https://github.com/fclairamb/solidping/commit/fb53d502abc2b1817ef7cbcb0aec6393f34b40fc))
* **http:** **Forcing HTTP/2 against an HTTP/1.1-only server always gives the clear error.** About 2% of such cleartext probes reported a generic connection error instead of "expected HTTP/2, but the server did not negotiate it". ([#547](https://github.com/fclairamb/solidping/issues/547)) ([b74bf7c](https://github.com/fclairamb/solidping/commit/b74bf7c2807feaecd325f9431cb05ca6c96173ea))
* **server:** **The platform watchdog no longer flags daily checks as stale.** A heartbeat check that runs once a day was reported as "silent for 95h" between the compaction of its last result and its next run. The watchdog now also reads the check's last result time. ([#542](https://github.com/fclairamb/solidping/issues/542)) ([bd4af36](https://github.com/fclairamb/solidping/commit/bd4af36d4725da0fc80258019c19fd4f3dde28a8))
* **api:** **The number of check types is the same everywhere.** The docs said 39 in one place and 43 in another. Every page now says 43. `GET /api/v1/check-types` has a new `excludedFromTally` field, true for `sleep` and `private-location`. The incidents API docs also list the parameters the server actually reads (`state`, `checkUid`, `cursor`). ([9947d0b](https://github.com/fclairamb/solidping/commit/9947d0b979108f0385c4905fe1e214e625de68fb))
* **deps:** update github.com/dop251/goja digest to 0c308c5 ([#546](https://github.com/fclairamb/solidping/issues/546)) ([cba413a](https://github.com/fclairamb/solidping/commit/cba413a9ebbfec823e00942722096890f4f1e34b))
* **deps:** update github.com/dop251/goja digest to 245c54f ([#551](https://github.com/fclairamb/solidping/issues/551)) ([90b9c25](https://github.com/fclairamb/solidping/commit/90b9c254551e24cc790c3a185655595a90380301))
* **deps:** update github.com/dop251/goja digest to 480b366 ([#545](https://github.com/fclairamb/solidping/issues/545)) ([b86f196](https://github.com/fclairamb/solidping/commit/b86f19673ae7195955ca2e1689438107e3f03df9))
* **deps:** update go dependencies (non-major) ([#543](https://github.com/fclairamb/solidping/issues/543)) ([87eb548](https://github.com/fclairamb/solidping/commit/87eb548046c2fc0f2087c8939d77460341c281f0))

## [0.38.3](https://github.com/fclairamb/solidping/compare/v0.38.2...v0.38.3) (2026-10-11)


### Bug Fixes

* **dash0:** **Shaking your phone opens the bug report.** It was planned but never wired. A shake is three strong jolts within one second, a single bump does not count, and the next shake is ignored for 2 seconds. Only touch screens listen, so a desktop never sees a motion permission prompt. On iOS the motion permission is asked on the first tap. It only works when bug reports are enabled. ([#524](https://github.com/fclairamb/solidping/issues/524)) ([b2c14de](https://github.com/fclairamb/solidping/commit/b2c14de4ca70be8a2b05b439239df3f8c26ca70a))
* **dash0:** **List settings such as `expectedStatusCodes` show as chips on the check page.** They used to be a separate bulleted block. They now sit in the settings grid, one chip per value, like in the edit form. ([#523](https://github.com/fclairamb/solidping/issues/523)) ([25156e3](https://github.com/fclairamb/solidping/commit/25156e3053572856fe2ff9dabddc66b210768c05))
* **dash0:** **The incident state is translated.** The "Recent incidents" card on the check page and the notifications page showed the raw `resolved` or `active` in every language. They now read "Résolu" in French, and so on. ([#525](https://github.com/fclairamb/solidping/issues/525)) ([f5262cc](https://github.com/fclairamb/solidping/commit/f5262ccdcd3d44c55eb1b4ee90e84d08d9b4dc22))
* **deps:** update github.com/dop251/goja digest to 0c9fae1 ([#527](https://github.com/fclairamb/solidping/issues/527)) ([c5ed1f1](https://github.com/fclairamb/solidping/commit/c5ed1f17b077e12e4a8ef2780071f9804f7495c1))
* **deps:** update github.com/dop251/goja digest to 9b0700c ([#521](https://github.com/fclairamb/solidping/issues/521)) ([9d1bcc3](https://github.com/fclairamb/solidping/commit/9d1bcc33800f0034df4aa3852ee17ff37b7eda3d))

## [0.38.2](https://github.com/fclairamb/solidping/compare/v0.38.1...v0.38.2) (2026-10-11)


### Bug Fixes

* **status-pages:** **Public status pages show up much faster.** On a page with 74 resources and 90 days of history, resources now appear in about 0.1 s instead of 1.1 to 1.9 s, and the browser is no longer frozen while it loads. The page loads in three stages: resources and active incidents first, then availability bars and response-time charts, then recent updates (last 7 days, with "Show older updates" for the rest). The first request starts before the JavaScript has downloaded. Bars and charts keep their space while they load, so rows do not move. A locked page still shows only the unlock form. ([#504](https://github.com/fclairamb/solidping/issues/504)) ([a269baa](https://github.com/fclairamb/solidping/commit/a269baa7e9e8702eb4fc7bfc91dba3afd22608f7))
* **dash0:** **The bug report screenshot shows what you see.** On a scrolled page it used to be a strip from the top of the page, and at the bottom of a page it showed the top instead. It now captures exactly the viewport, with fixed and sticky elements in place and scrolled lists and tables as you left them. ([#516](https://github.com/fclairamb/solidping/issues/516)) ([114c547](https://github.com/fclairamb/solidping/commit/114c54715fe1eeaaada4e55f69c44d9183c7a650))
* **dash0:** **The login page is centered on mobile.** The same fix applies to every sign-in, registration and password page. ([#490](https://github.com/fclairamb/solidping/issues/490)) ([ca250f6](https://github.com/fclairamb/solidping/commit/ca250f65aba95d2927cbee8a3f83e959cbeea9f9))
* **dash0:** **A tunneled check always names its bastion.** On the checks list, the "via" tooltip showed a generic label when the bastion was not on the current page, for example after a search. It now fetches the bastion's name. ([#512](https://github.com/fclairamb/solidping/issues/512)) ([d1bb246](https://github.com/fclairamb/solidping/commit/d1bb2462a7323550bc4765327cac5f117d61263d))
* **security:** **RDP checks no longer log the password at debug level.** The RDP client logged its outgoing packets in hex, including the one carrying the password, and its session keys. It now logs only their length. `github.com/moby/go-archive` (0.3.0) and `github.com/moby/sys/user` (0.4.1) are updated for two Dependabot alerts. ([#514](https://github.com/fclairamb/solidping/issues/514)) ([84dc69d](https://github.com/fclairamb/solidping/commit/84dc69d78a1b6c946a001d4f3792cd1a0a9f0a21))
* **deps:** update github.com/dop251/goja digest to 73dc7ed ([#503](https://github.com/fclairamb/solidping/issues/503)) ([d2f7bfa](https://github.com/fclairamb/solidping/commit/d2f7bfa683967ea323e87cbf854fa3195bb2d318))
* **deps:** update github.com/dop251/goja digest to a4bedf5 ([#499](https://github.com/fclairamb/solidping/issues/499)) ([638a4bb](https://github.com/fclairamb/solidping/commit/638a4bb2dedf8e65d1fbfba09d002f2d60b1cd2c))
* **deps:** update go dependencies (non-major) ([#517](https://github.com/fclairamb/solidping/issues/517)) ([9f6cbbc](https://github.com/fclairamb/solidping/commit/9f6cbbc81c799b1bea5c00bbb8d541e6405ef671))

## [0.38.1](https://github.com/fclairamb/solidping/compare/v0.38.0...v0.38.1) (2026-10-09)


### Bug Fixes

* **email:** **Transactional emails are readable in Gmail on Android dark mode.** Links and addresses now carry their own color, so Gmail no longer recolors them. The fallback URL block is plain wrapping text, phones get a full-bleed layout, and light surfaces are flat. ([#500](https://github.com/fclairamb/solidping/issues/500)) ([03be40c](https://github.com/fclairamb/solidping/commit/03be40ca854ff241755ed278ac7f74aa397a0aa4))
* **incidents:** **Deleting a check resolves its open incidents.** Every deletion path (single check, organization, test API) closes them with the new `check_deleted` resolution. Deleting one check sends a single "check deleted" resolved notification, organization deletion sends none. A late result can no longer reopen an incident on a deleted check, and incidents orphaned by earlier deletions are closed by migration `027_v0_39_0`. ([#500](https://github.com/fclairamb/solidping/issues/500)) ([03be40c](https://github.com/fclairamb/solidping/commit/03be40ca854ff241755ed278ac7f74aa397a0aa4))
* **integrations:** **Dashboard-created Pushover integrations deliver.** The form and the sender now agree on `user_key` and `api_token`, both stored encrypted, and existing rows are rewritten at startup. A missing setting is reported as `INTEGRATION_MISCONFIGURED` with the name of the setting instead of a delivery failure. The same fix applies to ntfy (`server_url`, `priority`, `auth_token`), and a test now fails when a form key is not read by its sender. ([#500](https://github.com/fclairamb/solidping/issues/500)) ([03be40c](https://github.com/fclairamb/solidping/commit/03be40ca854ff241755ed278ac7f74aa397a0aa4))
* **dash0:** **Port fields are easier to fill.** Check forms use the real default port per type, show common-port chips for TCP and UDP, drop the number spinner, split a pasted `host:port`, and show a server validation error only once the field was edited or the form submitted. ([#500](https://github.com/fclairamb/solidping/issues/500)) ([03be40c](https://github.com/fclairamb/solidping/commit/03be40ca854ff241755ed278ac7f74aa397a0aa4))
* **dash0:** **The bug report annotation works on phones and covers more.** The text tool is an inline input instead of `window.prompt`, charts appear in the screenshot, and the screenshot is cropped to the viewport. New pen, highlight and blur tools (blur is pixelated in the browser), four colors, redo, and select, move and delete. ([#500](https://github.com/fclairamb/solidping/issues/500)) ([03be40c](https://github.com/fclairamb/solidping/commit/03be40ca854ff241755ed278ac7f74aa397a0aa4))
* **system:** **Secrets entered on first setup are saved.** The SMTP password, JWT secret and inbox password were silently dropped when no value existed yet. Host, username and from are trimmed, the mail page shows which fields an `SP_EMAIL_*` variable overrides, the test email and real alerts use the same live configuration, and an SMTP 535 error says the username or password was rejected. ([#500](https://github.com/fclairamb/solidping/issues/500)) ([03be40c](https://github.com/fclairamb/solidping/commit/03be40ca854ff241755ed278ac7f74aa397a0aa4))
* **integrations:** **Discord webhook integrations deliver.** With no bot installed, a `webhook_url` now sends incident embeds (the bot still wins when both are set). Saving a Discord integration with a URL that is not a Discord webhook now fails with a validation error. ([#500](https://github.com/fclairamb/solidping/issues/500)) ([03be40c](https://github.com/fclairamb/solidping/commit/03be40ca854ff241755ed278ac7f74aa397a0aa4))
* **integrations:** **Self-hosted Discord setup is documented and shown in the dashboard.** The Discord settings pages list the login and install redirect URIs and the interactions endpoint to register, with a warning when the base URL is still localhost. `SP_DISCORD_REDIRECT_URL` is removed and only logs a startup warning if set. ([#500](https://github.com/fclairamb/solidping/issues/500)) ([03be40c](https://github.com/fclairamb/solidping/commit/03be40ca854ff241755ed278ac7f74aa397a0aa4))
* **ci:** The end-to-end job time limit is raised from 45 to 60 minutes. ([#500](https://github.com/fclairamb/solidping/issues/500)) ([03be40c](https://github.com/fclairamb/solidping/commit/03be40ca854ff241755ed278ac7f74aa397a0aa4))

## [0.38.0](https://github.com/fclairamb/solidping/compare/v0.37.0...v0.38.0) (2026-10-05)


### Features

* **status-pages:** **The status page and its TV view show your organization's name and logo.** The header displays the organization name, and the organization logo replaces the SolidPing mark when the page has no logo of its own (a page logo still wins). The TV board shows both above the headline. Only uploaded logos are shown; an external-URL organization logo is skipped because status pages only load first-party images. The public status page API gains `orgName` and `orgLogoUrl`.
* **checks:** **New `vnc` check type.** It connects to a VNC server, negotiates the RFB version (3.3, 3.7, 3.8), audits the offered security types (`requireAuth` defaults to true), logs on with VNC authentication when a password is set, and captures a screenshot. Failures carry stable codes such as `CONNECTION_FAILED`, `NOT_RFB`, `NO_AUTH_OFFERED`, `AUTH_FAILED` and `NO_FRAME`.
* **checks:** **Scripted VNC remote control from JavaScript checks.** `vnc.connect()` opens a session with incremental framebuffer updates, pointer and key input, and pixel, region hash and screenshot reads. One session per execution, 100 actions at most.
* **checks:** **The `vnc` check supports VeNCrypt (TLS) and Apple Remote Desktop.** It picks the strongest security type both sides support that your credentials satisfy, and falls back to the next one on a fresh connection. New config keys: `username`, `tlsVerify` (default false), `warningDays`, `criticalDays`. The VeNCrypt certificate is reported and graded, with new failure codes `TLS_FAILED` and `CERT_EXPIRY`.
* **auth:** **You can change your own email address, and a super admin can change anyone's.** `PATCH /api/v1/auth/me` takes `email` and `currentPassword`; `PATCH /api/v1/system/users/{uid}` does it for another user. The change clears email verification, signs the user out of their other sessions, notifies the old address and records an `auth.email_changed` event. Also available from the profile page and a new super-admin user edit page in the dashboard.
* **checks:** **HTTP checks can require HTTP/2 or HTTP/3.** The new `httpVersion` option takes `1.1` (default, unchanged behavior), `2` or `3`. With `2` or `3` the check goes down when the server does not negotiate that protocol, with an error such as `expected HTTP/2, got HTTP/1.1`. HTTP/3 runs over QUIC (UDP), so it is refused on checks that go through a tunnel. Every HTTP result that got a response now carries the negotiated protocol in `http_protocol` and, when the server sent one, its `Alt-Svc` header in `alt_svc`, so you can see a server advertising HTTP/3 before you require it. The option is also in the dashboard as an "HTTP version" select.
* **auth:** **`SP_ADMIN_EMAIL` sets the email of the seeded super admin** on the first start of an empty database, instead of `admin@solidping.io`.
* **checks:** **Every check now keeps a version history, with diff and restore.** Each change to a check's definition (dashboard, API, `sp apply`, MCP) records a version with its author and origin, up to the last 100. New endpoints list versions, diff two of them, restore an old one, and approve or reject proposed changes. Secrets are never stored in a version and are kept as is on restore. The dashboard has a History page on each check, and `check.updated` events now carry the version number.
* **checks:** **Describe a check in plain words and get a working `js` check.** An AI provider (`SP_AI_PROVIDER`, `SP_AI_BASE_URL`, `SP_AI_MODEL`, `SP_AI_API_KEY`; OpenAI-compatible or Anthropic) turns your prompt into a contract and a script, runs it until it passes, and stores it as a normal editable `js` check. The AI is never called while the check runs. When a check keeps failing because the target changed, a repair is attempted: with `repair: propose` (default) it becomes a proposed version you approve or reject, with `repair: auto` a verified repair is applied directly (at most once per check per 24 hours) and you get the diff. Secrets are never shown to the AI. Three MCP tools, `run_js_script`, `fetch_page` and `browser_snapshot`, let your own agent write scripts. SaaS orgs have a daily token budget, `maxAiTokensPerDay`. The check's edit page shows its prompt, contract and repair mode and regenerates the script from them, testing it with the check's stored secrets (`checkUid` on `POST /checks/ai/generate`). A screenshot asked for in the description is taken with `page.screenshot()`. A probe script the AI runs while exploring is never saved as the check. Generation streams its progress (`Accept: application/x-ndjson`), so Describe it and Regenerate show each step, and a failure says what went wrong with the model's last message and attempt. A description using a secret the check does not have (`secrets.PASSWORD` with no `PASSWORD`) is refused with a `VALIDATION_ERROR` naming it, instead of running the login with "undefined". Describe it is also offered from the new check form when the server has an AI provider.
* **checks:** **New `crawl` check type: find broken links, mixed content and sitemap errors on a whole website.** A crawl runs as short resumable slices (up to 20 URLs in about 10 seconds each), so it never blocks your other checks and a worker restart resumes it where it stopped. Options cover `respectRobots` and up to 20 `include` / `exclude` prefixes or globs. The result lists the count per finding type, the first 50 findings and `newFindings` (absent from the previous run), and incident notifications name the new findings first. The full report of the last 5 runs is downloadable from the check page or `GET /checks/{check}/crawl-reports`, and `GET` / `DELETE /checks/{check}/run` shows or cancels the run in progress. Each fetched URL counts as one execution against the checks-per-minute limit. A crawl runs from one cloud region only, never on a private location, with a minimum period of `1h` (default `24h`).
* **checks:** **New `health` check type: read your application's health endpoint and get one result per component.** It sends the same request as an HTTP check and understands Laravel `spatie/laravel-health`, Spring Boot Actuator, the IETF health check draft, ASP.NET Core HealthChecks, MicroProfile Health and any JSON with a top-level `status` (`format: auto` picks the right one). A failure reads "Redis is down", not "assertion failed". One check keeps one incident, and a new `incident.components_changed` event (no page) records when the set of failing components changes.
* **checks:** **DNS checks can detect record changes.** With `detect_changes: true`, the first run in each region stores its answer as a baseline, and any record added or removed later is reported under `changes` and turns the check down (or warning, with `on_change`). Each region keeps its own baseline because GeoDNS answers differ. **Accept current records** on the check page (or a PATCH with `baseline: {}`) runs every region right away and captures the new answer. A PATCH or `sp apply` that omits `baseline` keeps the stored one.
* **checks:** **Run any check once, right away, with Run now.** The check page header has a Run now button that runs the check in every region and shows the new status once each region has reported. Also available as `POST /api/v1/orgs/{org}/checks/{checkUid}/run-now` and as the `run_check` MCP tool. Limited to 3 runs per minute per check and 60 per hour per organization. A region already running the check is left alone.
* **integrations:** **New Slack (webhook) integration.** Post incident notifications to a Slack incoming webhook (`hooks.slack.com` only), no Slack app needed. It is added to the default and critical severities of new organizations. The two Teams integrations are now labelled Teams (webhook) and Teams (bot), and a create error shows the server's reason.
* **dash0:** **The check page shows the configuration like the edit form.** Settings are a key/value grid, a `js` script is shown in the editor (read-only) instead of on one line, and the AI-authored block uses the edit form's panel.
* **dash0:** **Recent incidents on a check tell degraded from down.** The table uses the Down / Degraded / SLO burn chip and colors of the incidents list, so a degraded incident no longer looks like an outage.


### Bug Fixes

* **checks:** **Browser selectors match elements only.** `page.text`, `page.click`, `page.fill`, `page.press` and `page.waitFor` (and the `browser` check's `waitSelector` and keyword search) also matched the selector as plain text, so `page.text("h1")` on a page whose inline style mentions `h1` failed with "encountered an undefined value". Selectors are now CSS only, through `querySelector`.
* **checks:** **A JavaScript check computing a `NaN` metric no longer loses its result.** A metric such as `Date.now() - start` with `start` unset produced `NaN`, which cannot be stored, so the whole result was dropped. Non-finite metrics are now skipped and non-finite output values become `null`.
* **checks:** **JavaScript check samples show the secrets they need.** The Redis, bearer chain and browser login samples read secrets without declaring them, so the form showed no field to fill them in. Loading a sample now adds the secret rows (names only, values empty).
* **icmp:** **ICMP checks report the average round trip as their duration.** The response time chart plotted the wall-clock time of the whole burst, so the default samples (`count: 2`, 1 s interval) showed about 1 s plus the RTT, for example 1047 ms for a 10 ms reply. On success the duration is now the average RTT (the same figure as `rtt_ms_avg`); a burst with no reply keeps the elapsed time. Rows already stored keep their old values and age out ([#466](https://github.com/fclairamb/solidping/issues/466))
* **deps:** update Go dependencies: goja and non-major bumps ([#469](https://github.com/fclairamb/solidping/issues/469), [#472](https://github.com/fclairamb/solidping/issues/472), [#474](https://github.com/fclairamb/solidping/issues/474), [#475](https://github.com/fclairamb/solidping/issues/475), [#476](https://github.com/fclairamb/solidping/issues/476), [#478](https://github.com/fclairamb/solidping/issues/478), [#481](https://github.com/fclairamb/solidping/issues/481), [#482](https://github.com/fclairamb/solidping/issues/482))

## [0.37.0](https://github.com/fclairamb/solidping/compare/v0.36.1...v0.37.0) (2026-09-30)


### Features

* **dash0:** **The check detail page and the checks list get a cleaner header.** The check detail header is redesigned, and the checks list header and filter bar are tidied, with shared filter triggers and a scope filter ([#464](https://github.com/fclairamb/solidping/issues/464)) ([abe5d38](https://github.com/fclairamb/solidping/commit/abe5d3884b53cb3f0a32ab1a23ab09aa6fc7e3f1))
* **mcp:** **The MCP server publishes a public server card** with initialize instructions and a registry lint, so Smithery indexes it with its tools and capabilities ([#464](https://github.com/fclairamb/solidping/issues/464)) ([abe5d38](https://github.com/fclairamb/solidping/commit/abe5d3884b53cb3f0a32ab1a23ab09aa6fc7e3f1))
* **deploy:** add an MCPB bundle for Claude Desktop and Smithery ([#458](https://github.com/fclairamb/solidping/issues/458)) ([13c78d2](https://github.com/fclairamb/solidping/commit/13c78d2b0e181ee98fbc223d607e0cd419eceb41))
* **ci:** the backend coverage badge is published to the README ([#464](https://github.com/fclairamb/solidping/issues/464)) ([abe5d38](https://github.com/fclairamb/solidping/commit/abe5d3884b53cb3f0a32ab1a23ab09aa6fc7e3f1))


### Bug Fixes

* **checks:** **Region freshness no longer warns about a region the check has left.** After automatic placement moved a check out of Paris, the detail page kept showing "No result from Paris" with a stale age. Regions the check is not placed in are now ignored, both on the page and in the MCP diagnose tool ([#464](https://github.com/fclairamb/solidping/issues/464)) ([abe5d38](https://github.com/fclairamb/solidping/commit/abe5d3884b53cb3f0a32ab1a23ab09aa6fc7e3f1))
* **deps:** update Go dependencies: goja, golang-ical v0.3.7, posthog-go v1.27.1 and non-major bumps ([#452](https://github.com/fclairamb/solidping/issues/452), [#456](https://github.com/fclairamb/solidping/issues/456), [#459](https://github.com/fclairamb/solidping/issues/459), [#462](https://github.com/fclairamb/solidping/issues/462))

## [0.36.1](https://github.com/fclairamb/solidping/compare/v0.36.0...v0.36.1) (2026-09-29)


### Bug Fixes

* **agentws:** **The server no longer times out busy agents on its own keepalive pings.** The
  event loop blocked on a ping while the frame reader waited on an unbuffered channel, so a data
  frame sitting ahead of the pong made the pong unreadable and busy agents were closed with
  `ping_timeout` every few minutes (142 of 146 disconnects on one agent). Liveness now counts
  anything the read path sees (frames, pongs, the peer's pings), the pinger runs outside the loop,
  and a connection closes only after two consecutive probe cycles with no sign of life. Dead-agent
  detection moves from 12.5 s to about 50 s. Shutdown now records `agent.disconnected` with reason
  `server_shutdown`, and three metrics are new: `solidping_agent_ws_conn_stale_total`,
  `solidping_agent_ws_conn_closed_total{reason}` and `solidping_agent_ws_reconnects_total`. No agent
  or wire change ([#453](https://github.com/fclairamb/solidping/issues/453)) ([1d99c15](https://github.com/fclairamb/solidping/commit/1d99c15172fdc31c650c352097e39e43d9086e69))

* **checkers:** **Check probes now always speak HTTP/1.1, even to targets that offer h2.** A probe
  cancelled over HTTP/2 left a stream that never completed in the pool, and every later probe rode
  that connection until `tcp_retries2` gave up: one 1-minute blip cost 16 failed probes. Checks,
  RDAP, the CDP probe and `GuardedHTTPClient` now share a pooled HTTP/1.1 transport
  ([#453](https://github.com/fclairamb/solidping/issues/453)) ([1d99c15](https://github.com/fclairamb/solidping/commit/1d99c15172fdc31c650c352097e39e43d9086e69))

* **deps:** update github.com/lunixbochs/struc digest to 8d528fa ([#435](https://github.com/fclairamb/solidping/issues/435)) ([f493e44](https://github.com/fclairamb/solidping/commit/f493e44b4b14428baefe8b417169e03eac0dbd07))

## [0.36.0](https://github.com/fclairamb/solidping/compare/v0.35.0...v0.36.0) (2026-09-28)


### Features

* **dash0:** **Events rows now name the private-location agent they are about.** `agent.connected`
  and `agent.disconnected` used to read identically whatever happened — same label, `System` as
  the actor, an empty Related column — so a day with 144 reconnects from a single agent never said
  *which* agent, *which* private location, or *why* it dropped. A row now shows the agent's name
  and its private location under the label, a disconnect spells out the reason (`ping timeout`,
  `revoked`, `server shutdown` or `error`) instead of leaving the reader to guess, and the Related
  column links the agent to **Organization → Private locations**. The payload was already recorded
  and already returned; the dashboard simply never read it. An unknown or absent reason renders
  nothing rather than a raw machine code, and rows predating the payload are unchanged
  ([#450](https://github.com/fclairamb/solidping/issues/450))
  ([9646540](https://github.com/fclairamb/solidping/commit/9646540e5b7c83bf580a0de3967315fa1db20289))

* **dash0:** **The Organization layout header uses the shared page header**, so the members page
  and every other Organization tab gets the same icon tile as the rest of the dashboard
  ([#450](https://github.com/fclairamb/solidping/issues/450))
  ([9646540](https://github.com/fclairamb/solidping/commit/9646540e5b7c83bf580a0de3967315fa1db20289))

### Bug Fixes

* **mcp:** **MCP tools now declare what they do and what they return.** Every tool carries a
  `title`, an `annotations` block (`readOnly` / `create` / `update` / `replace` / `delete`) and an
  object-rooted `outputSchema`, and the server negotiates protocol `2025-06-18` alongside
  `2025-03-26`, so a client keeps the version it asks for. Clients that decide what is safe to run
  unattended can now read the annotations instead of inferring it from prose. **A list tool that
  returned a bare JSON array now returns `{"data": [...]}`**, and delete/replace tools return small
  objects such as `{"deleted": true}` — a response-shape change for any client that parsed the
  array directly. Descriptions were rewritten to state the return value, the side effects and the
  exact auth each tool needs ([#448](https://github.com/fclairamb/solidping/issues/448))
  ([c99645b](https://github.com/fclairamb/solidping/commit/c99645bcec54ccbc7d6d16f467199322310f0ff1))

* **deps:** **Renovate runs `go mod tidy` on every module that depends on one it updated through a
  local `replace` directive.** Before, an update inside the vendored `server/third_party/grdp`
  module left `server/go.mod` pinned at the old pseudo-version and every Go job failed with
  "updates to go.mod needed" ([#446](https://github.com/fclairamb/solidping/issues/446))
  ([3460a4c](https://github.com/fclairamb/solidping/commit/3460a4c7a08866273ffd97a40696d1a7ad6fb5f1))

## [0.35.0](https://github.com/fclairamb/solidping/compare/v0.34.0...v0.35.0) (2026-09-27)


### Features

* **dash0:** **The events page's type filter now offers every event type SolidPing can
  record, grouped into families.** It used to offer seven hand-picked types; it now lists the
  whole catalogue under family headings — Incidents, Authentication, Integrations, On-call,
  and the rest — with a translated label for each in English, French, German and Spanish. A
  test pins that catalogue to the server's own `EventType*` constants, so a new event type
  cannot ship without turning up in the filter, and a hand-edited `?type=` naming a type the
  server cannot write is ignored instead of filtering the list to nothing
  ([#445](https://github.com/fclairamb/solidping/issues/445))
  ([2d2d6dc](https://github.com/fclairamb/solidping/commit/2d2d6dc1802c31b21203bc46f8ab59da277c1cca))

* **incidents:** **An incident that has not ended yet tints its row in its kind's colour** —
  light red for an outage, light amber for a degraded check, light violet for an SLO burn —
  so a list showing open and resolved incidents together separates what is happening from
  what ended at a glance. The tint sits one step lighter than the kind chip's own fill, so
  the chip still reads as the stronger element on top of it, and a resolved row keeps the
  card's background and the neutral hover
  ([#445](https://github.com/fclairamb/solidping/issues/445))
  ([2d2d6dc](https://github.com/fclairamb/solidping/commit/2d2d6dc1802c31b21203bc46f8ab59da277c1cca))

### Bug Fixes

* **dash0:** **The check detail Placement card no longer redraws once a second.** The
  per-region `· 7s ago` chips and the fail-quorum sentence above them are gone: the regions
  are still named in the placement summary line, and a regional issue is still called out by
  the amber banner. Nothing about placement changed — only the card's ticking clock did
  ([#445](https://github.com/fclairamb/solidping/issues/445))
  ([2d2d6dc](https://github.com/fclairamb/solidping/commit/2d2d6dc1802c31b21203bc46f8ab59da277c1cca))

### Documentation

* The *Security & Encryption* configuration page gains a **Tokens Are Stored Hashed**
  section: which credentials are stored as a one-way digest rather than encrypted — session
  refresh tokens, API tokens, invitation, registration and password-reset links, SSO handoff
  codes, status page kiosk tokens and agent enrollment tokens — and why SHA-256 rather than
  argon2id (they are CSPRNG output of at least 192 bits, verified on hot paths, while
  passwords and OAuth client secrets stay on argon2id). It also spells out the transparent
  upgrade, which hashes existing rows in place, and the warning that downgrading deletes
  every stored token. The configuration index now links to it
  ([#445](https://github.com/fclairamb/solidping/issues/445))
  ([2d2d6dc](https://github.com/fclairamb/solidping/commit/2d2d6dc1802c31b21203bc46f8ab59da277c1cca))

## [0.34.0](https://github.com/fclairamb/solidping/compare/v0.33.0...v0.34.0) (2026-09-27)


### Features

* **mcp:** **`solidping mcp --stdio` runs an MCP server in-process on a local database, with no HTTP listener.** It boots the database, migrations, jobs and check workers like `serve`, and speaks newline-delimited JSON-RPC on stdin/stdout, with every log line on stderr. The session acts as the owner of the default org; pick another with `--org` and `--user <email|uid>`. An unknown org or user, or a user who is not a member, stops the command with a message on stderr and exit code 1. This is what MCP directories need: a single `["solidping", "mcp", "--stdio"]` command, with no token and no HTTP bridge. With the published Docker image, run it with `--entrypoint /app/solidping` ([#443](https://github.com/fclairamb/solidping/issues/443)) ([d226e0c](https://github.com/fclairamb/solidping/commit/d226e0c933bfbfb4ae07e1880e8d382923b3979d))

* **cli:** **`sp mcp` bridges stdio to a remote SolidPing's MCP endpoint, for clients configured with a command.** Claude Desktop, Cursor and similar clients can now run `sp mcp` (also `solidping client mcp`) against solidping.io or a self-hosted instance, using the URL and token from `sp auth login` or `SP_TOKEN`. It keeps the MCP session across requests, closes it on exit, handles both JSON and event-stream replies, and renews an expired session token without prompting. The MCP docs have a `claude_desktop_config.json` snippet. `solidping client ...` commands now log to stderr instead of stdout ([#443](https://github.com/fclairamb/solidping/issues/443)) ([d226e0c](https://github.com/fclairamb/solidping/commit/d226e0c933bfbfb4ae07e1880e8d382923b3979d))

* **mcp:** **The public demo account can use MCP.** Every MCP request from a demo session was refused with `403 DEMO_READ_ONLY`, including the `initialize` handshake. Demo sessions now get the same rights over MCP as over the REST API: all reads, plus `create_check`, `update_check` and `delete_check` on checks the demo session created itself. Every other write tool answers a JSON-RPC error with the usual demo message and `data.code` `DEMO_READ_ONLY`. `serverInfo.version` now reports the real build version instead of `0.1.0` ([#443](https://github.com/fclairamb/solidping/issues/443)) ([d226e0c](https://github.com/fclairamb/solidping/commit/d226e0c933bfbfb4ae07e1880e8d382923b3979d))

* **checks:** **Browser screenshots now capture the first screen at 1280×800 instead of the full page.** Full-page captures of long pages sometimes never finished within the 5 s capture budget, and could push the browser container out of memory. A viewport capture takes about 1 s and 40 KB. Every browser session, JS checks included, now lays pages out at an explicit 1280×800 desktop viewport before the first navigation; before, Chrome's headless default of 800×600 applied. A keyword or `waitSelector` check on a site with a responsive layout may see different content at the new width. `page.screenshot()` in JS checks follows the same rule ([#443](https://github.com/fclairamb/solidping/issues/443)) ([d226e0c](https://github.com/fclairamb/solidping/commit/d226e0c933bfbfb4ae07e1880e8d382923b3979d))

* **checks:** **A failed "Capture now" is reported instead of waiting 3 minutes.** When the on-demand capture fails, the worker records why, the screenshots listing returns it as `captureOutcome` next to `data`, and the Screenshots card stops waiting and shows the reason. The 3-minute timeout remains for a run that never happens ([#443](https://github.com/fclairamb/solidping/issues/443)) ([d226e0c](https://github.com/fclairamb/solidping/commit/d226e0c933bfbfb4ae07e1880e8d382923b3979d))

* **incidents:** **The incidents list shows the full title and the kind of each incident, and can filter by kind.** Titles were cut after about 26 characters, which hid what happened for any check with a long slug. Each row now shows a kind chip (Down, Degraded, SLO burn) that reads independently from active or resolved, the full title, and the check name under it. The Check column is gone. A degraded incident that escalated links to the outage it caused. A new kind filter sits next to the state filter, backed by `GET /api/v1/orgs/{org}/incidents?kind=check,degraded,slo_burn`; an unknown value answers `400 VALIDATION_ERROR` ([#443](https://github.com/fclairamb/solidping/issues/443)) ([d226e0c](https://github.com/fclairamb/solidping/commit/d226e0c933bfbfb4ae07e1880e8d382923b3979d))

## [0.33.0](https://github.com/fclairamb/solidping/compare/v0.32.1...v0.33.0) (2026-09-26)


### ⚠ BREAKING CHANGES

* **api:** **`GET /metrics` now requires a bearer token, and answers 404 until one is set.** The endpoint used to be open to anyone who could reach the port, and its labels exposed per-org check and incident activity and every org slug. Set `SP_METRICS_SCRAPE_TOKEN` (or the `metrics.scrape_token` system parameter), then send `Authorization: Bearer <token>` from every scraper. In a Prometheus scrape config that is `authorization: { credentials: <token> }`; the Observability docs have a ServiceMonitor example. A missing or wrong token gets 401. `SP_PROMETHEUS_ENABLED` stays the master switch on top ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **mcp:** **OAuth confidential clients must now send their `client_secret` at the token endpoint.** The secret was issued at registration and never checked. A client registered with `token_endpoint_auth_method` set to `client_secret_post` or `client_secret_basic` now gets `401 invalid_client` unless it sends the secret in the request body or with HTTP Basic. Public clients (`none`, which covers the dashboard and MCP-native clients) are unaffected. Registration also rejects an unknown `token_endpoint_auth_method` instead of silently treating it as confidential. If a client registered before this release never sends its secret, set the `oauth.enforce_client_secret` system parameter to `false`: failures are then logged at WARN and the token is still issued, until the client is fixed ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **auth:** **`POST /api/v1/auth/register` always answers 200 with the same body, whether or not the email is already taken.** The old `409 EMAIL_ALREADY_TAKEN` told anyone which email addresses had an account. A taken email now gets the same "check your email" response, and no email is sent. The confirmation token is now stored hashed, so a registration still pending at upgrade time fails its first confirmation and the user registers again, inside the usual 3-day window ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **checks:** **The Better Stack importer rejects a `baseUrl` field with 400.** `POST /orgs/:org/checks/import/convert?source=betterstack` used to send the caller's Better Stack token to whatever host `baseUrl` named. Better Stack has a single API host, so the field is gone. Remove it from any script that sends it ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **integrations:** **Freebox pairing only accepts a Freebox address as `baseUrl`, and no override at all on SaaS.** The pairing handshake used to POST to any `baseUrl` it was given. The host must now be a private LAN address (RFC 1918 or IPv6 ULA) or a `*.freebox.fr` name, on port 80, 443 or 8443, with plain `http` allowed only in those two cases. Loopback, link-local and arbitrary DNS names are refused. The same rule applies to a settings update and to a stored address before the pairing-status endpoint dials it. With `SP_DEPLOYMENT_MODE=saas`, only the default `http://mafreebox.freebox.fr` is accepted and the dashboard disables the field ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **status pages:** **Status pages now send a strict Content Security Policy, so external resources in custom CSS and incident Markdown no longer load.** A `url()` pointing at another host in the custom stylesheet, and an external image in an incident update, are blocked by the browser. Upload the logo through Branding, inline small assets as `data:` URIs, or have the operator allow the host with `SP_HEADERS_CSP_EXTRA_SOURCES` (for example `img-src https://cdn.acme.com`). A status page shown in an iframe on another site is now refused too: add that site's origin in the new "Status page embedding" card of the organization settings (API field `statusPageAllowedEmbedOrigins`) ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **cli:** **Release binaries are published compressed only: `.gz` for Linux and macOS, `.zip` for Windows.** New releases no longer carry the bare `sp` and `solidping` files, so a URL like `releases/latest/download/sp-linux-amd64` returns 404 from v0.33.0 on. Download `sp-linux-amd64.gz` and `gunzip` it, or `sp-windows-amd64.zip`, which holds a single `sp.exe`. The same applies to `solidping-*`. The Windows build used to ship as `.exe.gz`, which Windows cannot open without an extra tool. Older releases keep their bare files ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **checks:** **A check created without a region list is now placed automatically on 2 regions.** Until now every check was pinned to the regions it was created with, which in practice meant the system default region, and a dead region stopped it. New checks default to `placement: auto` with `regionCount: 2`, so each one counts as 2 runs per period against `maxChecksPerMinute`. If the org's limit cannot fit 2, the check gets the largest count that fits and the response says so. Send an explicit `regions` list to pin a check as before. On upgrade, existing checks stay pinned, except those whose regions exactly match the system `default_regions`: they switch to automatic with the same region count, so their cost and usual region do not change. Config-as-code exports an automatic check with `placement`, `regionCount` and `regionPool`, and no `regions` ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **incidents:** **A check running from 3 or more regions now opens an incident when a majority of its regions fail, not only when all of them do.** Before, any passing result cleared the confirmation clock, so an incident needed every region to fail for the whole confirmation period. The new `failQuorum` setting makes the rule explicit. It defaults to `all` for 1 or 2 regions (the same behavior as before) and to `majority` for 3 or more. To keep the old behavior on a check with 3 or more regions, set `failQuorum` to `all` ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **checks:** **On SaaS shared workers, a check target that resolves to a private address is refused.** With `SP_DEPLOYMENT_MODE=saas`, a check whose target resolves to loopback, RFC 1918, CGNAT, link-local (including the cloud metadata address `169.254.169.254`), IPv6 ULA or another non-public range now ends in Error with "target resolves to a non-public address, denied by egress policy". Run these checks from a private-location agent, where private targets are allowed by default. Self-hosted installs are unchanged. An operator can set the policy either way with `SP_EGRESS_ALLOW_PRIVATE=true` or `false`, or the `egress.allow_private_targets` system parameter ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **notifications:** **Notification URLs with embedded credentials are refused everywhere, and private URLs are refused on SaaS.** Webhook, Gotify, ntfy, Matrix, Google Chat and Mattermost integrations now follow the same egress policy as checks. A URL carrying a username or password (`https://user:pass@...`) is rejected with `400 VALIDATION_ERROR` on every deployment; move the credentials into a header or the service's own token setting. On a SaaS deployment, a URL that resolves to a non-public address can no longer be saved, and an existing one fails at delivery instead of sending. Self-hosted installs keep allowing private URLs by default ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **checks:** **On SaaS, Docker checks only run from a private location.** A Docker check on a shared worker could read that worker's own Docker socket. With `SP_DEPLOYMENT_MODE=saas`, creating or updating a Docker check now fails with `400 VALIDATION_ERROR` unless it is pinned to private locations only, and an existing one on shared regions returns an error result without touching the socket. The check-type catalog shows this restriction up front. Self-hosted installs and agents are unaffected ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **auth:** **SSO logins no longer put tokens in the redirect URL, and `redirect_uri` must be a relative path.** Every federated login (Google, GitHub, GitLab, Microsoft, Discord, Slack, OIDC, SAML) used to land on the dashboard with `access_token` and `refresh_token` in the query string, and followed any `redirect_uri` it was given. It now redirects to `/d/auth/complete?code=...` with a single-use code valid for 60 seconds, redeemed through `POST /api/v1/auth/handoff/exchange`. A `redirect_uri` that is not a same-origin relative path is ignored and the user lands on their dashboard home. Anything that read tokens from the SSO redirect must switch to the code exchange. The old `?access_token=` handoff and `/api/v1/auth/slack/exchange` keep working for one release to cover rolling upgrades ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **checks:** **The degraded detection dry run is removed, along with the `degradedWouldFireAt` field and the `?wouldHaveFired` list filter.** v0.32.0 stamped a "would have been flagged degraded" time on checks with degraded detection off, and showed it as a banner and a checks-list filter. A check with detection off is now simply not evaluated. Detection stays off for checks that predate the feature and on for new ones; turn it on per check ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))


### Features

* **checks:** **a check that stops producing results now shows "No data" instead of keeping its last status forever.** When a region died, its checks kept reading "up" on the dashboard, the status page and the badges, because nothing ever replaced the last result. A per-minute sweep now moves any enabled check with no result for `max(3 x period, 5 min)` to the new `stale` status, shown as "No data since 13:41" in gray. It sends no notification and leaves open incidents open, with "monitoring interrupted" and "monitoring resumed" entries on their timeline. The first real result brings the check back. The check page lists each region's last result, status pages say "No data, last checked 13:41", badges render a gray "no data", and the API gains `?status=stale`, `lastResultAt` and `with=region_freshness`. API clients with a strict status enum need to accept `stale` ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **availability:** **availability and SLOs now say how much of a window was actually measured.** An 8-hour gap in an otherwise healthy 24-hour window reported a plain 100%, as if the check had been watched the whole time. Availability now compares the probes received with the probes expected for the check's period and regions, and returns the gap as `coverage` and `unmeasuredSeconds`; the same window now reads about 67% coverage with no downtime. Downtime is counted over measured time only. SLOs expose `dataCoverage` and spend their budget over measured time. The dashboard flags low coverage next to an SLO attainment and on availability rows, chart tooltips say "measured 67% of the interval", and status page day and hour bars say how much of the bucket was measured ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **checks:** **when a region goes offline, the orgs whose checks stopped are told within minutes.** A dead region used to show up only in an hourly operator digest, and the orgs whose checks stopped running were never told. A per-minute sweep now marks a cloud region offline about 5 to 6 minutes after its last worker beat. Every org with a check that runs only from that region gets one email to its owners and admins listing the checks that are not being checked, then one recovery email with the outage duration, plus `region.offline` and `region.recovered` events. The checks list, check page and check form show a banner, red when a check is not running at all, amber when it runs from fewer regions. Operators are notified at the transition through `platform_watchdog.recipients`, and `GET /orgs/:org/regions` gains `status` and `offlineSince` ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **checks:** **automatically placed checks move to a healthy region when one of theirs goes dark.** When the region sweep sees a region offline, every automatic check running there is moved, in place, to the next healthy region in its candidate order (org default regions, then system default regions, then the rest), and runs right away. The move respects the check's `regionPool` and the region's capabilities (headless Chrome, IPv4, IPv6), and is recorded as a `check.placement_changed` event on the check page. A recovered region moves nothing back. Pinned checks and private locations never move. The check form now opens on "Regions: Automatic (2 regions)" with a "Choose regions" link to pin, the check page shows the placement and each region's last result, and the checks list has a "Switch to automatic placement" bulk action with a dry-run count (`POST /api/v1/orgs/:org/checks/auto-placement`). MCP `create_check` and `update_check` expose the same fields ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **incidents:** **a single failing region is now visible as a regional issue.** A target unreachable from one region only used to make the check flip silently between up and validating, and never surfaced anywhere. When some regions fail but fewer than the check's `failQuorum`, the check page shows an amber "regional issue" banner naming the failing regions and the rule, and the placement block marks when each region started failing. No incident opens and nobody is paged. The check form's Incident tracking section gains "Regions that must fail" (Default, All regions, Majority or a number), shown from 2 regions, with what it resolves to. The API returns `failQuorum`, `effectiveFailQuorum` and a `regionalIssue` block, config-as-code carries `failQuorum`, and MCP `diagnose_check` reports the regional issue. Status pages show it as a warning ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **agents:** **every private location now has a liveness monitor, so an offline agent opens an incident.** When the agent of a private location stopped, its checks went quiet and nobody was told, although the org is the only one who can restart it. Each private location now comes with a monitor of the new `private-location` check type: up when all its agents are connected, warning when some are stale (named in the result), down when none is, citing when the last one was seen and why it disconnected. It notifies through the org's usual integrations, does not count toward the check limit, and is created for existing locations at upgrade. Deleting it turns it off for that location, and the Private Locations page offers a one-click re-enable. The page also shows each agent's online or offline state and each location's state. Agents now write `agent.connected` and `agent.disconnected` events ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **checks:** **heartbeat and email checks are now evaluated centrally, not inside a region.** A passive check was evaluated by a worker in one of its regions, so a dead region silenced it and a private-location region turned it into errors. The jobs node now evaluates every heartbeat and email check once per period, with no region involved. These checks no longer have regions: the region picker is gone from their form, a `regions` list sent through the API, MCP or config-as-code is accepted and dropped, and existing ones lose theirs at upgrade. A new passive check that has never received a signal now stays in "created" for its first 2 periods instead of going down at once ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **checks:** **browser and JS checks get a Screenshots card on the check page, with a "Capture now" button.** A check's screenshots could only be found by opening its incidents one at a time, and a failing run that opened no incident kept nothing. The check page now shows the latest capture (time, region, trigger, incident link) with older ones in a strip below. Failing runs that open no incident keep their capture too, the last 5 per check. "Capture now" asks the next run to take a screenshot whatever the verdict, and the card updates when it lands. It is limited to 1 request per check per minute and 20 per org per hour. The API gains `GET /orgs/:org/checks/:checkUid/screenshots` and `POST .../capture` ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **checks:** **HTTP checks can refuse redirects to another host, and record where a redirect chain went.** A new `redirect_host_policy` option (`any` by default, or `same-host`) makes an HTTP check fail when a redirect points to a different host, instead of following it. The dashboard shows it as "Redirect host policy" next to "Follow redirects", and JS checks accept the same option as `redirectHostPolicy` on `http.get` and friends. Every redirected request now reports its `redirect_chain` in the result. Wherever the egress policy refuses private targets, it now applies to every redirect hop, not only the configured URL ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **status pages:** **public status pages move to the electric blue identity without overriding customer theming.** Status pages kept the old palette after the dashboard changed. They now use the dashboard's neutrals and primary blue, and the subscribe and unlock buttons carry the blue gradient. There is no page glow or accent gradient on a customer's page, and a custom stylesheet still wins over every default. Four new theming variables are documented for the buttons: `--primary`, `--primary-foreground`, `--primary-gradient` and `--gradient-foreground`. The browser theme color, the TV mode shell and the embed widget follow the same palette instead of the old crimson ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **dash0:** **the login, registration and password screens match the electric blue dashboard.** The auth screens still used the old blue and crimson aurora. The aurora panel now sits on the sidebar navy with a cyan and blue glow, the login button uses the same gradient as every other primary action, and phone-width pages show a single SolidPing mark instead of two stacked ones. The 404 and no-org pages get the same treatment ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **email:** **notification and account emails use the electric blue identity.** The email header, accent bar, links and primary button move from the old blue and crimson palette to the dashboard's navy and blue gradient. Every gradient has a solid fallback for mail clients that ignore gradients. Status banners are unchanged ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **docs:** **the documentation site moves from pink to the electric blue identity.** `/docs` now uses the dashboard's primary blue in both themes, the hero and footer use the dashboard gradient and sidebar navy, and the navbar has a thin gradient border ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **dash0:** **the dashboard's "Recent activity" card now looks like the Events page.** The two rendered the same events differently: the card still used emojis while the Events page had moved to icons. They now share one table. The card hides its Actor column on narrow screens so it no longer pushes the page sideways at phone width, and the Events page gains the milestone descriptions the card used to show alone ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **i18n:** **hundreds of dashboard strings that were still English are now translated in French, German and Spanish.** The French login page said "Sign in with passkey". The 2FA login step, the passkey and 2FA account settings, the Discord integration, the check-type picker, the period select, form validation messages and many labels written straight into the code are now translated. On public status pages, the status update card and timeline are translated, with relative times in the page language. Spanish now uses "tú" consistently. A test now fails on any French, German or Spanish value left identical to English unless it is listed as intentional, and a lint rule flags English text written directly in the dashboard's JSX ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **dash0:** **dashboard errors now reach PostHog error tracking when analytics is enabled.** The PostHog project received no exception events at all, because exception capture was never turned on. Unhandled errors, unhandled promise rejections and `console.error` calls are now captured, and crashes caught by an error boundary are reported once with their component stack or route. Credentials in exception messages and stack URLs are redacted, and a known email-scanner crash signature is filtered out. The Analytics docs describe exactly what is sent ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))


### Bug Fixes

* **checks:** **degraded incidents can now be opened on PostgreSQL, and turning detection off closes the open one.** A database constraint from an older migration only allowed check and SLO incidents, so on PostgreSQL no degraded incident could ever be created in v0.32. That constraint is widened. Turning degraded detection off on a check now resolves its open degraded incident, and the Slack and email notifications say detection was turned off instead of "steady again" ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **checks:** **a browser check that fails by timing out now keeps its screenshot.** A hung page or a selector that never appears is the failure most worth a screenshot, and it was exactly the one that lost it: the probe used its whole timeout, leaving the capture less than a second. The worker now grants the capture its own 5 second budget on top of the check timeout, on the server and on private agents. The check's own timeout is unchanged, so a slow target gets no extra time to answer ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **scheduling:** **per-minute background jobs now run every minute instead of about every 5.** A job scheduled for later was only picked up by a 5-minute fallback timer, so SLO burn evaluation, snooze expiry, degraded evaluation and the other per-minute sweeps ran 240 seconds late on average in production. The job runner now wakes for the earliest pending job, including when an already-queued job is moved earlier. The "Processing stats" log line also reported its average delay in milliseconds under a seconds label; it now reports seconds ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **agents:** **region health no longer reports every private location as having no live worker.** Region health only counted cloud workers, so every private location looked dead, and two orgs using the same location name were merged into one row. Private locations are now counted from their org's connected agents and listed per org. The `solidping_workers_active` metric is now actually set, and three gauges that were never written (`solidping_check_up`, `solidping_check_status_streak`, `solidping_checks_configured`) are removed. New metrics `solidping_region_dark` and `solidping_checks_stale` are published ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **auth:** **refresh tokens, API tokens, invitation links and registration links are now stored hashed.** A copy of the database used to be enough to take over sessions: refresh tokens, personal access tokens, MCP OAuth refresh grants and invitation tokens were stored in plain text. Only a SHA-256 hash is stored now, and the same goes for registration confirmation links. Existing sessions, tokens and outstanding invitations keep working through the upgrade. Downgrading to an earlier version deletes every stored token, which signs every user out and revokes every API token and OAuth grant ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **auth:** **logging out now ends the session on the server.** `POST /auth/logout` only cleared the cookie, so anyone holding the refresh token kept a working session after the user logged out. The session is now deleted, and its refresh token is refused right away. API tokens are not affected by a logout ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **auth:** **two-factor codes are limited to 5 attempts per 15 minutes per user.** After a correct password, TOTP and recovery codes could be guessed without limit. Both now share a budget of 5 attempts per 15 minutes per user, which requesting a new login step does not reset. Past it, the API answers `429 RATE_LIMITED` and the login page shows a translated "too many attempts" message ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **auth:** **an SSO login started from another org's login page no longer kicks a real member out with "session expired".** When the org whose login page was used refused the user, they got a session attached to no org, and opening their own org then failed every request and bounced them to the login page. They now land signed in on an org they belong to, with a note that their join request was sent to the other org. An org-less session opening an org it belongs to also switches into it correctly ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **dash0:** **PostHog session replay no longer records login tokens.** With PostHog analytics enabled, session replay recorded the page's original URL after every SSO login, including the access and refresh tokens in its query string. Replay now redacts tokens, codes and single-use links (password reset, invitation, registration confirmation) from recorded URLs and events, and header and body capture is forced off. Tokens recorded before this release stay in PostHog, so operators who ran session replay should revoke the SSO sessions of that period. Server errors sent to Sentry also redact the same query parameters ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **dash0:** **the dashboard sends a Content Security Policy, and every HTML page is protected against framing.** No page sent a CSP or a framing policy. The dashboard now allows scripts only from itself (plus the configured PostHog host), and the docs, the `/openapi` explorer and the one-click acknowledge and unsubscribe pages can no longer be framed by another site. JSON API responses are unchanged. Operators can add sources with `SP_HEADERS_CSP_EXTRA_SOURCES`, described on the new Security Headers docs page ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **rate limits:** **the anonymous bug report endpoint is rate limited and capped.** `POST /api/mgmt/report` had no limit, so anyone could fill storage with screenshots and flood the linked GitHub repository with issues. It now allows 5 requests per minute per IP, stores at most 100 MB of reports per org (`SP_APP_FEEDBACK_MAX_STORAGE_BYTES`, `0` disables the quota, over quota answers 413), and opens at most 20 GitHub issues per hour ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **dash0:** **logging out no longer logs 3 to 4 "token refresh failed" errors.** The dashboard kept refreshing data and its live connection while the logout request was in flight, and each request raced into a token refresh that had nothing to refresh. Logout now stops background requests and closes the live connection first, while the logout request itself can still refresh an expired token so the session is really revoked ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **dash0:** **delete confirmation buttons show a readable white label.** The label color token they used did not exist, so the text fell back to the page color: dark navy on red in light mode. The token now exists, the red is slightly darker so white text passes contrast in both themes, and the design reference's delete example is red again ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **dash0:** **the organization "Parameters" tab is renamed "Variables".** In French, the Parameters and Settings tabs were both called "Paramètres". The tab holding `${param:KEY}` values is now "Variables" in every language. The syntax, route, API and CLI names are unchanged ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **dash0:** **integration names are no longer cut to a few characters in the integrations list.** The name column got none of the row's spare width, so on a phone it showed 89 of 349 pixels. It now takes the spare width, and on narrow screens the status badge moves under the name ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **api:** **the OpenAPI spec lists every check type.** Its check-type enums named only six types, so a generated client rejected heartbeat, email and database checks. The MCP `create_check` and `list_results` tools had the same kind of hand-written list. Both now follow the server's registry ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **mcp:** **`update_check` no longer claims an empty `regions` array pauses a check.** It resets the check to the default regions and the check keeps running. The description now says so and points at `enabled` to pause or resume. `create_check` also describes the real region fallback order ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

* **entitlements:** **the server no longer warns that variables it actually reads are ignored.** At boot, `SP_ENTITLEMENTS_BILLING_UPGRADE_TOKEN_SECRET`, `SP_SYSTEM_AGENT_ENROLLMENT_TOKENS`, `SP_SUPPORT_RETENTION_DAYS` and `SP_TEST_PG_BINARIES_PATH` were reported as "Unrecognized SP_* environment variable is ignored". For the first one, the warning even suggested a different variable that would have weakened how upgrade tokens are signed ([#439](https://github.com/fclairamb/solidping/issues/439)) ([f1cce84](https://github.com/fclairamb/solidping/commit/f1cce843b326bdc30cd07d8dde3c80f165632dc4))

## [0.32.1](https://github.com/fclairamb/solidping/compare/v0.32.0...v0.32.1) (2026-09-24)


### Bug Fixes

* **docker:** **v0.32.0 shipped without its Docker images; this release publishes them.** The v0.32.0 server image (`ghcr.io/fclairamb/solidping`) and `sp` image (`ghcr.io/fclairamb/solidping/sp`) both failed to build: the RDP client added in that release is vendored as a local Go module, and the Dockerfiles downloaded dependencies before copying it in, so `go mod download` stopped with `third_party/grdp/go.mod: no such file or directory`. The release binaries and `sp` downloads were published normally, but `latest` still pointed at v0.31.1, so anyone running the image did not get v0.32.0. v0.32.1 contains exactly the v0.32.0 features plus this fix. The Docker images were only ever built from a release tag, so no pull request exercised them; the dependency layer of both Dockerfiles is now built on every pull request, which makes this kind of break fail before release instead of after ([#437](https://github.com/fclairamb/solidping/issues/437)) ([90f32ac](https://github.com/fclairamb/solidping/commit/90f32ace923e657f962093ba8e52c079b832a6d9))

## [0.32.0](https://github.com/fclairamb/solidping/compare/v0.31.1...v0.32.0) (2026-09-24)


### Features

* **checks:** **a check that fails intermittently, or answers far slower than usual, is no longer invisible.** A production check with 7 failures in 113 probes (93.8% availability, one successful probe that took 11.1 s against a 453 ms baseline) produced zero incidents, zero notifications and zero history — every failure was followed by a success before the confirmation period elapsed, and nothing read response time as a signal at all. Degraded detection adds a statistical rule alongside the existing outage detector: it fires when M of the last N countable probes match a failure or a slow pattern (5 of 60 failures, or 3 of 6 slow probes over a threshold, by default — both configurable per check, in the check form's new "Degraded detection" section, with a one-click suggestion at roughly 2x the check's observed p95 latency), and resolves the same way. A degraded episode opens its own incident kind — visible in history, the timeline and notifications — but is deliberately not an outage: it never pages on-call, never cascades to dependents, never counts against availability, SLOs or uptime reports, and only reaches a status page if that page explicitly opts in. The chart shades the episode's span in amber rather than plotting isolated dots, and the notification wording says "degraded" and "currently up", never "down". Upgrading is silent: the feature ships **off** for every existing check and **on** for new ones, and while off, a dry run stamps only "this check would have been flagged degraded at …" with a banner and a deep link, so nothing starts paging on its own — enabling it is a deliberate, per-check decision ([#429](https://github.com/fclairamb/solidping/issues/429)) ([8147bf7](https://github.com/fclairamb/solidping/commit/8147bf7e8b78ceda7f0df0c897b5673fb9f8e5b0))

* **checks:** **RDP checks can now prove a user can actually log on, not just that the listener answers the handshake.** `checkrdp` used to stop at the pre-auth X.224 negotiation — proof the port is open and which security protocol it offers, nothing about whether a user can reach a desktop. A Windows server with a full disk, a broken profile service, an expired licence server or a hung logon script still read green. Optional `username`/`password`/`domain` fields now drive a full NLA (CredSSP + NTLMv2) logon through a vendored, cgo-free RDP client: after the handshake the checker waits for the screen to settle, can capture a screenshot of the desktop, and ends the session either by logging off (default) or disconnecting, leaving it running for a faster reattach next run. Authenticated runs get dedicated failure states (auth rejected, logon timeout, server-initiated disconnect) and a raised timeout ceiling (45s default, 90s max) for profile load. Because every authenticated run is a real interactive Windows logon — it can consume an RDS licence and, on single-session servers, disconnect a real logged-in user — the minimum period is floored at 15 minutes, and the docs call out using a dedicated monitoring account, never a person's. The same capability reaches `js` check scripts as a new `rdp` object mirroring `browser`: `rdp.connect()`, `click`/`type`/`key` (Unicode input events, so the target's keyboard layout doesn't matter), `pixel`/`regionHash`/`waitForStable` assertions, and explicit `logoff()`/`disconnect()` ([#431](https://github.com/fclairamb/solidping/issues/431)) ([5196877](https://github.com/fclairamb/solidping/commit/51968770bb99cd5038128d17d691409a18384ebf))

* **auth:** **"Forgot password" no longer silently sends nothing to a user who signed up through SSO.** A user with a nil password hash (Google, GitHub, Microsoft, SAML, OIDC, LDAP sign-in) hit the same generic "a reset link has been sent" response as everyone else, except no email ever arrived — a recurring support confusion, since the only alternative, the authenticated change-password endpoint, requires already knowing how to log in. Password reset now runs the same token flow (same rate limits, same 1h TTL) for SSO-only users, and the confirmation step already knew how to set a first password for a nil hash. The email itself now also names how the user normally signs in — "You usually sign in with Google" — so someone who forgot they use SSO learns that instead of just getting a new password. The HTTP response stays identical in every branch, so the API still never reveals whether an account uses SSO ([#431](https://github.com/fclairamb/solidping/issues/431)) ([5196877](https://github.com/fclairamb/solidping/commit/51968770bb99cd5038128d17d691409a18384ebf))

* **checks:** **a check's degraded-detection configuration now survives config-as-code export/import.** The six degraded-detection fields — the failure/slow-probe thresholds and their windows, the slow-response threshold, and the enabled flag — were never carried by `ExportCheck`, `UpsertCheckRequest` or the import path, so a check customized away from the defaults silently reverted to them on an export/import round trip. The nullable numeric fields now export as the raw pointer value (`nil` omitted from the document, not the resolved default), matching the existing rule for `TracerouteOnFailure`: freezing today's effective default into every export would make an explicit opt-out indistinguishable from "never configured", and would re-apply a stale default forever after a re-import ([#431](https://github.com/fclairamb/solidping/issues/431)) ([5196877](https://github.com/fclairamb/solidping/commit/51968770bb99cd5038128d17d691409a18384ebf))

* **dash0:** **the dashboard trades its stock-shadcn blue for a stronger "electric blue" identity.** Primary actions now run a cyan-to-indigo gradient instead of a flat mid-blue fill, the same gradient extends to the page header's icon tile, and a faint glow sits at the top of every org page. The sidebar is now always dark navy in both light and dark mode rather than near-white, so the app is no longer one flat light plane, and a new hero variant of the KPI tile anchors one headline stat per page. The crimson `--brand` token is untouched and now reads as the one warm accent against blue chrome, instead of the theme's only accent. Every new primitive and pattern is documented on the design reference page (`/d/orgs/<org>/design-reference`), which stays the single source of truth for dash0 UI work ([#431](https://github.com/fclairamb/solidping/issues/431)) ([5196877](https://github.com/fclairamb/solidping/commit/51968770bb99cd5038128d17d691409a18384ebf))

* **status pages:** **the public status-page API can now skip the availability history and response-time chart a caller does not render.** Both endpoints always returned every section — for a 200-resource page that includes up to 100 daily-availability points and 100 response-time points per resource, most of it unused by a TV wallboard or an integration that only wants status. A new `include` query parameter (e.g. `?include=availability` or `?include=`) narrows the response to just the sections asked for; omitting it returns the same payload as before, byte for byte ([#429](https://github.com/fclairamb/solidping/issues/429)) ([8147bf7](https://github.com/fclairamb/solidping/commit/8147bf7e8b78ceda7f0df0c897b5673fb9f8e5b0))

* **checks:** **every check type's `config` shape is now published as a JSON Schema, both over the API and in each release.** The shape of a check's config — which fields a `kubernetes` or `oracle` check accepts — used to live only in prose and in Go validator code, so no editor or CI linter could complete or validate a config-as-code manifest without reading the source. `GET /api/v1/checks/schema` lists every check type's schema and `GET /api/v1/checks/schema/{type}` serves one (public, no auth required — a schema describes what this build supports, not an organization's data); the full set also ships as `check-config-schemas.tar.gz` alongside each release for tooling that shouldn't have to reach a running instance first. The schemas are generated from the same structs the validators run on, so a schema can never drift from what the API actually accepts — and they are explicitly documentation, not a validator: `sp checks validate` remains the source of truth ([#429](https://github.com/fclairamb/solidping/issues/429)) ([8147bf7](https://github.com/fclairamb/solidping/commit/8147bf7e8b78ceda7f0df0c897b5673fb9f8e5b0))

* **deploy:** **SolidPing now has a one-click Coolify template.** `deploy/coolify/solidping.yaml` imports directly as a "Docker Compose Empty" resource in Coolify — a single container on SQLite, pinned to the current release since Coolify does not support floating tags. Coolify's own template catalog still requires 1,000 GitHub stars to list it automatically, so this is available today for anyone who wants to import the file directly while that listing is pursued separately ([#429](https://github.com/fclairamb/solidping/issues/429)) ([8147bf7](https://github.com/fclairamb/solidping/commit/8147bf7e8b78ceda7f0df0c897b5673fb9f8e5b0))

* **status pages:** **the second reader of a status page inside 15 seconds now costs the server nothing, and N readers arriving at once cost one computation.** Every public read recomputed the page from scratch — sections, up to 200 per-resource lookups, availability buckets, the response-time seam, incidents, updates — so two wallboards, a README badge and a customer hitting refresh were four independent recomputations of one answer, queueing on the same connection pool. The computed view is now memoized in process for 15 seconds, keyed by page and payload shape, and concurrent misses collapse into a single computation through `singleflight`: the load shape of an incident, when everybody opens the page at once and the infrastructure behind it is already unhealthy, is now one slow render instead of fifty. Fifteen seconds is a quarter of the 60 s the HTTP directive already promises, so nothing a reader sees gets staler — and an operator's own edit is never delayed at all: every write that changes a page's public body (page and section and component CRUD, selector reconcile, logo and favicon, custom domain, incident publications including auto-publish and auto-resolve, status updates) evicts that page immediately, from a table in code that two tests keep honest. The access gate is unchanged and runs on every single request, ahead of the memo: a `password` page still 401s anybody without the cookie, warm memo or not, and taking a page private hides it that instant. Public responses also gained `stale-while-revalidate=30`, so the reader whose browser copy expired one second before the spike gets the old number immediately and the refresh happens in the background instead of blocking the render ([#429](https://github.com/fclairamb/solidping/issues/429)) ([8147bf7](https://github.com/fclairamb/solidping/commit/8147bf7e8b78ceda7f0df0c897b5673fb9f8e5b0))

* **status pages:** **a TV wallboard now shows an outage within a second of loading, instead of waiting for the whole page payload.** The board rendered nothing until the full public page arrived — on a 200-resource page with 90 days of history that is 3.2 MB and about 7 seconds, and the room stared at "Loading" the entire time. It read exactly one thing out of that expensive payload: the page-level uptime percentage, a mean over 7 or 90 days that cannot move between two polls. The board now makes three reads in the order a room needs them. The incident history is the fastest of them (about 10 ms) and paints first: the state, the open incidents, the recently-resolved strip and "days since the last incident" are on the wall while the page itself is still in flight, and its name, status counts and named failing checks fill in around them when it lands — no flash, no remount. The page read asks for neither optional section, so it carries the rollup, the counts and the per-check statuses and nothing else. The uptime number comes last, off the cheap summary endpoint, refreshed every five minutes instead of every 15-30 seconds; a slow or failing summary hides the number and never touches the rest of the board. One correctness fix comes with it: the open incidents and the incident history used to be read off two different payloads fetched seconds apart, so the headline's severity and the incident panel below it could describe two different instants — the board could name an incident in the panel that the headline knew nothing about. Both now come from the same response ([#429](https://github.com/fclairamb/solidping/issues/429)) ([8147bf7](https://github.com/fclairamb/solidping/commit/8147bf7e8b78ceda7f0df0c897b5673fb9f8e5b0))

* **status pages:** **availability bars, badges, SLOs and the availability API are several seconds faster: the per-bucket numbers are now computed in the database.** One helper answers every availability figure in the product — "per check, per bucket: how many probes, how many up, maintenance share, response-time sum/min/max, slow samples" — and it computed them by fetching **every matching result row** and folding them in Go. The aggregation job only writes an hour rollup once the hour has aged past the raw retention, so under the default 24 h the newest day of every check is always raw: a 200-resource public status page with a week of history read 267,449 rows, sorted them to disk (a 12.8 MB external merge), and shipped them all across the wire to produce 400 numbers — 3.1–3.4 s inside the request, most of it transfer and row scanning. The counters are now a `GROUP BY` per index side: 400 rows instead of 267,449, no sort, ~0.5 s. Nothing about the numbers changes — the Go accumulators stay in place as the reference semantics, the SQL mirrors them field for field, and a parity test per database engine folds the same deliberately nasty fixture both ways and requires identical results. Two safety row caps go away with the row path, and that is a correctness fix in its own right: they existed to bound how many rows the fold had to hold, and when one engaged it logged a warning and returned a **silently wrong availability percentage** to a public page ([#429](https://github.com/fclairamb/solidping/issues/429)) ([8147bf7](https://github.com/fclairamb/solidping/commit/8147bf7e8b78ceda7f0df0c897b5673fb9f8e5b0))

* **status pages:** **a response-time point is now a p95 over its period everywhere on the chart, and the page reads a fraction of the rows it used to.** The recent end of the chart — the probes newer than the newest hourly rollup — was plotted as individual probes. The server fetched every one of them (~1,300 per component on a 7-day page; 292,843 rows for a 200-component page) and then kept roughly **one in ninety** to fit the 100-point budget, so a single arbitrary probe stood in for ninety minutes of monitoring and its spike, or its absence of one, was not representative of anything. Meanwhile the hourly points next to it carried a real p95 over sixty probes. That seam is now computed in the database: one point per bin — 15 minutes on a 24 h page, 1 hour on any longer one, never coarser than the hourly rollups beside it — carrying a p95 over every probe in the bin plus the probe counts the tooltip already showed for rollup points. The whole chart is the same kind of number end to end, and the newest point is the open bin, which moves as probes land. The read shrinks by the same amount the plotting was throwing away: a query-plan test pins the seam at **one row per (component, region, bin)** — at most ~110 rows per component for a 26 h seam at 15-minute bins, against the ~8,640 the row-shaped read ships for the same window on the same data. That is expected to take a second or more off a large page's render; the row count is the part that is measured here, the wall-clock gain will depend on the deployment. The p95 is deliberately the *same* nearest-rank definition the aggregation job writes into `duration_p95`, pinned against the job's own helper by a test, because each seam point is eventually replaced by the hourly rollup covering the same probes — an interpolating percentile would have made the chart visibly step every time the aggregation job ran. One incidental fix: a component whose only recent row was the one-time "check created" marker no longer contributes a phantom point, since the statuses excluded from availability are dropped before binning ([#429](https://github.com/fclairamb/solidping/issues/429)) ([8147bf7](https://github.com/fclairamb/solidping/commit/8147bf7e8b78ceda7f0df0c897b5673fb9f8e5b0))

* **server:** **every HTTP response is now gzip-compressed — a 3.2 MB status page transfers as ~200 KB.** Nothing in the stack compressed responses: the server ignored `Accept-Encoding` entirely, so a 200-resource public status page with a week of history shipped its full uncompressed JSON, and the status-page bundle's JS shipped uncompressed too — the difference between a TV wallboard loading in 7s on a fast link and 12s on a slower one. SolidPing now gzip-compresses JSON, HTML, CSS, JS, SVG and XML/Atom/YAML bodies over 1 KiB at the outermost handler, so this applies to every install with no operator action and no reverse proxy required — `SP_SERVER_COMPRESSION` (default `true`) is a one-line way out for an operator who'd rather spend the CPU at their own proxy. A proxy that also compresses is unaffected: a response that already carries `Content-Encoding` passes through untouched ([#429](https://github.com/fclairamb/solidping/issues/429)) ([8147bf7](https://github.com/fclairamb/solidping/commit/8147bf7e8b78ceda7f0df0c897b5673fb9f8e5b0))

* **cli:** **the `sp` binary is a third of its former size: ~32 MB bare, ~12 MB gzipped, down from ~99 MB and ~31 MB.** A config-validation CLI had no business being ~99 MB. It was linking every checker's *implementation* — Kubernetes client-go, Oracle's go-ora, the JS engine, gRPC, Docker, ClickHouse, Mongo, Kafka — because `sp checks validate` reaches the server's own validators through the checker registry, and Go links whole packages: asking for the config half dragged in the execution half with it. Each checker's config now lives in its own light `config` sub-package (the struct, its parsing, its key constants and its whole rule set, including the name/slug defaulting), and the CLI reaches them through a new config-only registry that links no protocol client. Nothing about validation changes: it is still the very same Go validators the live create/update path runs, still fully offline, and the server binary is unchanged. The `.gz` twins stay published alongside the bare files ([#429](https://github.com/fclairamb/solidping/issues/429)) ([8147bf7](https://github.com/fclairamb/solidping/commit/8147bf7e8b78ceda7f0df0c897b5673fb9f8e5b0))

* **cli:** **every `sp` binary now ships with a gzip twin, cutting the download from ~99 MB to ~12 MB.** The bare-binary naming kept download URLs stable, but bare is also uncompressed — and `sp` links the server's whole checker registry (k8s, Oracle, JS, gRPC, …), so every release asked a metered or slow connection for ~99 MB. Each release now also publishes `sp-linux-amd64.gz` and friends — the same version-free names with `.gz` appended, listed in `sp-checksums.txt` like the rest — so `releases/latest/download/sp-linux-amd64.gz` is the same stable contract at a third of the size; decompress with `gunzip` and the bare files remain the canonical, unpinned URLs. The install docs show the `.gz` route ([#424](https://github.com/fclairamb/solidping/issues/424)) ([aa6a29a](https://github.com/fclairamb/solidping/commit/aa6a29a825d12fc4f24257fcca953dae52c99fe9))


### Bug Fixes

* **deps:** update github.com/chromedp/cdproto digest to a19bff2 ([#428](https://github.com/fclairamb/solidping/issues/428)) ([d3c84e9](https://github.com/fclairamb/solidping/commit/d3c84e9c1f68cc682959012db4b98513f41bd723))
* **deps:** update go dependencies (non-major) ([#430](https://github.com/fclairamb/solidping/issues/430)) ([89370c3](https://github.com/fclairamb/solidping/commit/89370c36cb6055fd52d04de6b1652eb0416f8913))
* **deps:** update go dependencies (non-major) ([#433](https://github.com/fclairamb/solidping/issues/433)) ([c823aee](https://github.com/fclairamb/solidping/commit/c823aee60d6c52e0dad1a47ae8ee69c29a61c3db))
* **deps:** update module github.com/aws/aws-sdk-go-v2/service/s3 to v1.113.3 ([#432](https://github.com/fclairamb/solidping/issues/432)) ([269eccc](https://github.com/fclairamb/solidping/commit/269eccc84fc74e5b13718adc7cc55f4bc60a2483))
* **deps:** update module github.com/ibm/sarama to v1.61.0 ([#421](https://github.com/fclairamb/solidping/issues/421)) ([4a2c021](https://github.com/fclairamb/solidping/commit/4a2c021ae1ca5685e4bfcdcf24af8df1914c93bf))
* **deps:** update module github.com/posthog/posthog-go to v1.26.0 ([#427](https://github.com/fclairamb/solidping/issues/427)) ([ced291c](https://github.com/fclairamb/solidping/commit/ced291c9decaf6a381e303a8e1a1cb2ea86ce8a9))

## [0.31.1](https://github.com/fclairamb/solidping/compare/v0.31.0...v0.31.1) (2026-09-22)


### Bug Fixes

* **cli:** **the `sp` release downloads now have version-free names, and Windows gets a build.** Every release published the CLI as `sp_<version>_<os>_<arch>.tar.gz` — a name that changes with every release — so a `releases/latest/download/…` URL (the natural way to fetch the current version in a script or CI job) could never work, and there was no Windows binary at all. The assets are now bare binaries named like the server's: `sp-darwin-amd64`, `sp-darwin-arm64`, `sp-linux-amd64`, `sp-linux-arm64` and `sp-windows-amd64.exe`, with a single `sp-checksums.txt`. `https://github.com/fclairamb/solidping/releases/latest/download/sp-linux-amd64` is now a stable contract no matter which version is latest, Windows users get a runnable `.exe` with no tar step, and the install docs and CI snippets are updated to match ([#417](https://github.com/fclairamb/solidping/issues/417)) ([a6ed0e1](https://github.com/fclairamb/solidping/commit/a6ed0e1cab03dff2f6b6b4d3bb7ae1e43bb9e5ad))
* **discord:** **pressing Acknowledge on a Discord alert now posts the acknowledgment into the incident's thread, not just the channel.** The alert card in the channel was rewritten in place ("✅ #100 … acknowledged by @you") and the button-press handler also posted a follow-up — but into the alerts channel, never into the incident's thread, even though the comment that opened the thread and every later follow-up ("Incident resolved", …) land there. The acknowledgment notice now resolves the incident's thread from the same mapping the notification sender wrote when the alert was posted — un-archiving it first, the way a late resolve already had to — so the conversation about the incident carries its own acknowledgment. An incident with no thread (thread creation denied, or a DM destination) still gets the notice next to the alert, as before ([#420](https://github.com/fclairamb/solidping/issues/420)) ([4722147](https://github.com/fclairamb/solidping/commit/47221474a2360d590d1febfb11ad12041b5c238e))
* **deps:** update module github.com/aws/aws-sdk-go-v2/service/s3 to v1.113.2 ([#416](https://github.com/fclairamb/solidping/issues/416)) ([7e24d89](https://github.com/fclairamb/solidping/commit/7e24d895b3d57df129b05b1f4769549af432eba4))

## [0.31.0](https://github.com/fclairamb/solidping/compare/v0.30.0...v0.31.0) (2026-09-21)


### Features

* **badges:** **status badges now react to hover — availability percentages per segment and per-bucket response times, no JavaScript required.** The `uptime-bar` row's segments and the `response-time-graph` row's buckets each carry a hidden tooltip: hovering a bar segment dims it and shows its time range and availability percentage (`Wed Jan 7: 99.8%`), and hovering the graph shows a vertical band highlight, the bucket's average response time (`Wed Jan 7 → 304ms`) and a red marker dot pinned to the exact point on the line. Because this rides on CSS and `<title>` tooltips inside the SVG, no script is involved — but how much you get depends on the embedding: `<object>`, `<iframe>` and inline SVG give the full interaction in every browser, while Chrome and Safari render a plain `<img>` in a non-interactive static-image mode where hover never fires (Firefox still shows the tooltips). The badge builder's preview now defaults to the interactive `<object>` embed — with a switch to the plain image preview and a ready-to-paste interactive HTML snippet — so what you preview is what an interactive embed renders. A side effect: tooltips are not width-gated the way the printed in-bar percentages are, so 24h/30d/90d bars now expose every segment's percentage on hover even where the label never fit ([#414](https://github.com/fclairamb/solidping/issues/414)) ([1f6bff1](https://github.com/fclairamb/solidping/commit/1f6bff18d9f2671147e2032b6812b8e9c93260fc))
* **status pages:** **a section can now follow a check group through a real selector.** The By-group membership mode gained a `checkGroupUid` picker in the section dialogs (name and slug asked first, like every other editor), the service validates that the group exists before saving, and a group deleted later empties the sections that followed it — the editor shows an amber warning for that state rather than a silently empty section. The picker's round trip is pinned by e2e ([#414](https://github.com/fclairamb/solidping/issues/414)) ([1f6bff1](https://github.com/fclairamb/solidping/commit/1f6bff18d9f2671147e2032b6812b8e9c93260fc))
* **icmp:** **burst sampling now accounts for itself truthfully.** Packets are sent concurrently and replies collected asynchronously, so one lost reply no longer truncates the run and reports never-sent packets as lost; the burst carries its own execution budget (`count × timeout + (count-1) × interval`) instead of the per-packet timeout having to fit the whole run, records `rtt_ms_jitter` (standard deviation over the burst) alongside min/max/avg, widens the interval floor to 10 ms, and starts the burst reader before the first packet is sent so an early reply is never dropped ([#414](https://github.com/fclairamb/solidping/issues/414)) ([1f6bff1](https://github.com/fclairamb/solidping/commit/1f6bff18d9f2671147e2032b6812b8e9c93260fc))
* **status pages:** **the response-time chart plots time as time.** The X axis is a real time axis bounded to the page's history window, so two adjacent points that are days apart no longer render as neighbors; region series with nothing in the window are dropped instead of drawn as empty lines. The new axis behavior is pinned by e2e ([#414](https://github.com/fclairamb/solidping/issues/414)) ([1f6bff1](https://github.com/fclairamb/solidping/commit/1f6bff18d9f2671147e2032b6812b8e9c93260fc))


### Bug Fixes

* **deps:** update module github.com/posthog/posthog-go to v1.25.3 ([#412](https://github.com/fclairamb/solidping/issues/412)) ([8f6a4dc](https://github.com/fclairamb/solidping/commit/8f6a4dc5160365ab2ad0a68ed171052de3375cad))

## [0.30.0](https://github.com/fclairamb/solidping/compare/v0.29.2...v0.30.0) (2026-09-21)


### Features

* **admin:** **super-admins can now list and search every user on the instance.** Answering "does alice@acme.com have an account, and which organizations is she in?" used to require guessing the organization first and looking from inside it; accounts belonging to no organization, or to several, were effectively invisible. A new Users tab in the server settings (super-admin only, read-only) searches and pages across the whole instance and shows each account's memberships, including empty ones. Searching `%` or `_` matches those characters literally, and deleted users, deleted memberships and memberships in deleted organizations are all handled instead of leaking through ([#406](https://github.com/fclairamb/solidping/issues/406)) ([3506c8f](https://github.com/fclairamb/solidping/commit/3506c8fff9cba94e54c13c4eaba7ef71dab04df9))
* **discord:** **a person can now be paged on Discord.** The bot could alert a channel but not a human: escalation steps targeting a person, operator notices and the account page's Test button all skipped Discord because there was no Discord contact type. A member can now bind a `discord` contact (via a Discord sign-in already on file, or a link round trip that mints no session), and on-call mentions, operator notices and per-check routing can reach their DMs. A member who has DMs closed falls through to their next notification route instead of the page being counted as delivered, on-call mentions fall back to a self-declared identity when no admin mapping exists, and Acknowledge pressed inside a DM resolves the right organization instead of answering "this server is not connected" ([#406](https://github.com/fclairamb/solidping/issues/406)) ([3506c8f](https://github.com/fclairamb/solidping/commit/3506c8fff9cba94e54c13c4eaba7ef71dab04df9))
* **discord:** **the legacy webhook transport is retired.** The bot migration left both halves live: the dashboard still showed an empty Webhook URL field under the "install the bot" panel on instances that had the bot, and the sender still fell back to webhook delivery. The field is now hidden when the bot can be installed, the webhook sending path is gone — an integration with no destination fails loudly instead of silently, and the stored URL is display-only — and comments ingested through the bot now carry a "via Discord" badge on the timeline ([#409](https://github.com/fclairamb/solidping/issues/409)) ([e89710d](https://github.com/fclairamb/solidping/commit/e89710ddcccb7768ee5106cb3c468bb172ce54fb))
* **status pages:** **a section can now follow a check group.** Until now the only way to put a group's checks on a status page one by one was to invent a label that mirrored the group and remember to set it on every new check. A dynamic section accepts a third membership mode, **By group**: every check in the group is listed on its own, and a check moved into the group later appears with nobody touching the page. Deleting the group empties the section instead of silently publishing stale members, and the editor shows an amber warning for that state rather than a neutrally empty section. The add/edit dialogs ask for the section's name and slug first again, with the always-visible membership legend carrying the discoverability ([#411](https://github.com/fclairamb/solidping/issues/411)) ([e3c87e8](https://github.com/fclairamb/solidping/commit/e3c87e8752cae9575768c20543669aa14492ef64))
* **icmp:** **burst sampling, made usable.** An ICMP check can now send a burst of up to 600 packets spaced as little as 50 ms apart, and the burst now gets its own execution budget (`count × timeout + (count-1) × interval`) instead of the per-packet timeout having to fit the whole run. Packets are sent concurrently and replies collected asynchronously, so a burst takes `(count-1) × interval + timeout` whether or not packets are lost — previously one lost packet at a high `timeout` consumed the budget and truncated the burst, reporting packets that were never sent as lost and inflating packet loss. A new `rtt_ms_jitter` figure (standard deviation over the burst) is recorded alongside `rtt_ms_min`/`max`/`avg` ([#411](https://github.com/fclairamb/solidping/issues/411)) ([e3c87e8](https://github.com/fclairamb/solidping/commit/e3c87e8752cae9575768c20543669aa14492ef64))
* **dash0:** **the ICMP burst settings are reachable from the form.** `count`, `interval`, `packet size` and `ttl` were server-side only — a user measured one sample per 10 seconds, concluded the product could not do better, and left without ever learning the burst feature existed. They now live in a collapsed section of the ICMP check form with a one-line summary of what the burst does ("10 packets, 100ms apart, every run"); the interval control is disabled at a single packet, and values set through the API survive unrelated edits in the dashboard ([#411](https://github.com/fclairamb/solidping/issues/411)) ([e3c87e8](https://github.com/fclairamb/solidping/commit/e3c87e8752cae9575768c20543669aa14492ef64))


### Bug Fixes

* **deps:** update module github.com/urfave/cli/v3 to v3.13.0 ([#408](https://github.com/fclairamb/solidping/issues/408)) ([5c10ab5](https://github.com/fclairamb/solidping/commit/5c10ab519378004af14f221d7ca028724ede0019))

## [0.29.2](https://github.com/fclairamb/solidping/compare/v0.29.1...v0.29.2) (2026-09-19)


### Bug Fixes

* **slack:** **escalation pages sent to Slack were being dropped silently, and the channel picker and test button had stopped working.** The bot token had moved into the encrypted `settings_private` envelope, but almost every reader still looked at the public `settings` map only, so a freshly installed app worked until the next server restart and then appeared to lose its token. The worst case was an escalation step that pages someone over a Slack DM: it logged a line, returned zero sends, and the on-call person was never contacted. Reading the token is now one shared code path used by every consumer, the OAuth install no longer writes the token into public settings at all, and an organization with more than one Slack integration resolves to its default one instead of an arbitrary row. A genuinely uninstalled app now says "Slack app not installed for this organization" rather than "slack client not configured", which read like a problem with your instance ([#402](https://github.com/fclairamb/solidping/issues/402)) ([4547c61](https://github.com/fclairamb/solidping/commit/4547c61d4843d1c0887aa1a1c5d7bbded7baa3e0))
* **on-call:** **channel alerts now name the person who is actually being paged.** The mention only ever fired when step 1 of the escalation policy happened to point at a schedule, so an organization whose step 1 was the Slack channel itself and whose schedule sat at step 2 got no mention at all. Escalations were worse than silent: they always named step 1, even when it was step 3 that fired and was paging somebody else. The notification now carries the step that actually fired and names that step's targets, falling back to the first step naming a person or a schedule. A member who signed in with Slack, or who added their own Slack contact under Account, is now mentioned without an admin having mapped them by hand, and Account -> Notifications shows them how they will appear. Handles are never resolved across workspaces: a contact is only used when its workspace matches the integration. The line now reads `On call: @alice` instead of `alice - you are on call for this.`, which read like a message addressed to Alice rather than telling the channel who is on call ([#402](https://github.com/fclairamb/solidping/issues/402)) ([4547c61](https://github.com/fclairamb/solidping/commit/4547c61d4843d1c0887aa1a1c5d7bbded7baa3e0))
* **discord:** **the bot no longer offers an install it cannot finish.** Signing in with Discord needs three settings; the bot needs five. The install routes and the install button were gated on the login check, so a deployment holding only the login credentials advertised the bot anyway and sent anyone who clicked it into an OAuth round trip that could not complete. That is what a user hit in production. The routes are no longer mounted and the button is no longer rendered unless the bot is fully configured, and the server logs one warning at boot naming the settings that are missing. Signing in with Discord is unchanged ([#402](https://github.com/fclairamb/solidping/issues/402)) ([4547c61](https://github.com/fclairamb/solidping/commit/4547c61d4843d1c0887aa1a1c5d7bbded7baa3e0))
* **dash0:** **two controls that looked live and went nowhere.** The Incidents count on a check's page now opens the incident list filtered to that check, and stays inert when the count is zero. The Slack member-mapping picker used to show "Pick a person..." on rows it had just labelled Matched, and offered an empty, fully interactive dropdown whenever the workspace member list failed to load. It now shows who each row is mapped to whether or not that list is available, reports why the list failed using the message the API actually returned, and disables itself instead of pretending it can be used ([#402](https://github.com/fclairamb/solidping/issues/402)) ([4547c61](https://github.com/fclairamb/solidping/commit/4547c61d4843d1c0887aa1a1c5d7bbded7baa3e0))
* **deps:** update module github.com/dustin/go-humanize to v1.1.0 ([#394](https://github.com/fclairamb/solidping/issues/394)) ([c91d1dd](https://github.com/fclairamb/solidping/commit/c91d1dd3917a19969791b68bd106204b00cb3bb0))
* **deps:** update module github.com/go-webauthn/webauthn to v0.18.2 ([#404](https://github.com/fclairamb/solidping/issues/404)) ([cadacf7](https://github.com/fclairamb/solidping/commit/cadacf75c96cea7d1480fa2bb0ab350dfb3c51b8))
* **deps:** update module github.com/gosnmp/gosnmp to v1.45.0 ([#401](https://github.com/fclairamb/solidping/issues/401)) ([f99928a](https://github.com/fclairamb/solidping/commit/f99928ae814d8c9475fbe7a0dfae660e0e6b247d))

## [0.29.1](https://github.com/fclairamb/solidping/compare/v0.29.0...v0.29.1) (2026-09-17)


### Bug Fixes

* **docs:** **the API reference is reachable at `/docs/api`, and its 275 endpoints are
  grouped by topic instead of being one flat alphabetical wall.** The generated landing
  page lived at `/docs/api/solidping-api`, a slug of the spec title, so the obvious URL
  returned a 404, and so did the "API reference" link on the dashboard's API tokens page.
  It is now at `/docs/api`. The endpoint list is now 31 tag groups (Checks, Incidents,
  Status Pages, On-Call Schedules, and so on), each with its own landing page written from
  the tag's description. The nine multi-word tags read as "Maintenance Windows" rather
  than "MaintenanceWindows", in the reference sidebar and in the `/openapi` Swagger
  explorer alike. The License block rendered as an empty heading and now links to
  AGPL-3.0. Every operation page kept its URL, so existing links and bookmarks still work
  ([#391](https://github.com/fclairamb/solidping/issues/391))
  ([9089dcb](https://github.com/fclairamb/solidping/commit/9089dcb8f274c10eea3b63084495ea48353b9e20))
* **deps:** update github.com/dop251/goja digest to 793a2a6 ([#388](https://github.com/fclairamb/solidping/issues/388)) ([1c81ebe](https://github.com/fclairamb/solidping/commit/1c81ebe12cede1b3269b637cfac6a4cf326d10b3))
* **deps:** update module google.golang.org/grpc to v1.84.0 ([#392](https://github.com/fclairamb/solidping/issues/392)) ([0bddd78](https://github.com/fclairamb/solidping/commit/0bddd78fd160debd35d8670ffb3049b2463ff329))

## [0.29.0](https://github.com/fclairamb/solidping/compare/v0.28.2...v0.29.0) (2026-09-17)


### Features

* **dash0:** **the left menu is grouped, and Organization is finally in it.** Fourteen flat entries with no headings became twelve under four labels — Monitoring, Alerting, Public status, Administration — and the collapsed icon rail is unchanged. Organization had exactly one entry point in the whole app, a line in the avatar menu in the bottom-left corner, which is why finding it took people a while; it is now the first Administration entry for admins, and the avatar entry stays. "My pages" was a pun on *paging* sitting three rows under "Status Pages", where it can only read as "status pages that belong to me" — it is your own alert history, and it is now "My alerts". "Status Updates" is now "Updates & notices", because the shared "Status" prefix on two adjacent rows meaning unrelated things was the entire problem. Jobs is now visible only to super admins (the API is deliberately unchanged, so `sp jobs` keeps working for org admins). Discovery moved under Organization with redirects from the old URLs, badges moved under the check they belong to, and the org-wide Dependencies page is gone — check dependencies themselves are untouched, and are still set on the check form, shown on the check page, and still drive incident rollup ([#387](https://github.com/fclairamb/solidping/issues/387)) ([7ccd3ea](https://github.com/fclairamb/solidping/commit/7ccd3eaca0cca094fb691fb1c79a299e65fafc4a))
* **checks:** **HTTP checks can assert on the response body as text, with an operator instead of another bespoke key.** `bodyAssertions` takes `eq`, `neq`, `contains`, `not_contains` and `regex`, each with an optional `ignoreCase`, and the dashboard form finally exposes the matchers — the flat `body_expect` / `body_pattern` family existed in the backend but no UI reached them. This is the difference between checking a health endpoint properly and not: `body_expect: HEALTHY` matches "UNHEALTHY", so an ASP.NET Core service reporting itself unhealthy was reported as up. `eq` trims surrounding whitespace so a trailing newline does not break a check, `ignoreCase` folds at pattern-compile time so anchored regexes still behave, and it applies to JSONPath assertions too. The existing `body_expect`, `body_reject`, `body_pattern` and `body_pattern_reject` keys are untouched and keep working ([#387](https://github.com/fclairamb/solidping/issues/387)) ([7ccd3ea](https://github.com/fclairamb/solidping/commit/7ccd3eaca0cca094fb691fb1c79a299e65fafc4a))
* **dash0:** **"Publish on a status page" now reaches the page you already have.** The button navigated straight to the create-a-new-page flow, so anyone who already had a status page was sent to make a second one. It now opens a dialog listing your pages and their sections, and it recognises a check that is already published — directly, through its group, or through a section's label rule — and says so instead of offering you a duplicate. Creating a new page is still one click away. The section-membership choice (manual, all checks, or by label) is also now the first thing you see when adding a section rather than a control below the name, since a section that picks up new checks automatically is the thing most people wanted and could not find. Manual stays the default: auto-publishing checks to a public page is a disclosure decision, not a convenience ([#387](https://github.com/fclairamb/solidping/issues/387)) ([7ccd3ea](https://github.com/fclairamb/solidping/commit/7ccd3eaca0cca094fb691fb1c79a299e65fafc4a))
* **mcp:** **the MCP endpoint answers an anonymous `initialize`, so directories can list the server.** MCP directories probe a server by starting it and sending the `initialize` handshake; ours replied `401`, which blocked a listing outright. Only `initialize` and `notifications/initialized` are anonymous, and they return the server name, version, protocol version and capability flags — all public facts, identical for every caller, with no session minted. `tools/list`, `resources/list` and every `tools/call` still require a token ([#387](https://github.com/fclairamb/solidping/issues/387)) ([7ccd3ea](https://github.com/fclairamb/solidping/commit/7ccd3eaca0cca094fb691fb1c79a299e65fafc4a))
* **docs:** **labels have a documentation page for the first time**, which matters now that they decide what appears on a public status page. It covers the key/value rules, how filtering ANDs across pairs, the autocomplete endpoint, the recommended `public=true` opt-in for anything customer-facing, and setting labels from config-as-code and the CLI. Check groups and labels sound interchangeable and are not, so both pages now carry the same blunt comparison: a check belongs to one group and carries any number of labels. The status pages guide gained a "my new check isn't showing up" answer near the top instead of ninety lines down, and an explainer for page vs publication vs update ([#387](https://github.com/fclairamb/solidping/issues/387)) ([7ccd3ea](https://github.com/fclairamb/solidping/commit/7ccd3eaca0cca094fb691fb1c79a299e65fafc4a))
* **cli:** **`sp checks import --from uptime-kuma-db kuma.db` migrates straight from a Kuma 2.x install.** The importer shipped in v0.7.0 only reads the 1.x backup JSON, and Kuma 2.0 removed the screen that produced it — so anyone who had been running 2.x since its October 2025 release, which by now is most Kuma users, had no supported way in. `sp` now opens the SQLite database Kuma always keeps on disk, read-only and WAL-aware so a monitor added since the last checkpoint is not missed, and rebuilds the same JSON the server converter already understands from the `monitor`, `tag` and `monitor_tag` tables alone. It never touches `heartbeat`, `notification`, `user` or `api_key` — the database also holds notification secrets and password hashes the CLI has no reason to read, and running on the user's own machine means only the handful of KB the converter needs ever leaves it, not the multi-GB file itself. Kuma on MariaDB/MySQL has no `kuma.db` and is out of scope; pointing the command at such an instance's data directory names that explicitly rather than reporting a generic "not a SQLite database" ([#382](https://github.com/fclairamb/solidping/issues/382)) ([03b34a0](https://github.com/fclairamb/solidping/commit/03b34a0514c5b71ddd7d5c0b9f7a62f965257e23))
* **checks:** **the `rabbitmq` check can now alert on memory and disk headroom before RabbitMQ's own watermarks trip.** In `management` mode, the check already asked the broker whether its resource alarm was *already* active — up until the exact moment a publisher got blocked, with no earlier warning. It now also reads each node's memory and disk figures from `GET /api/nodes` and grades them against two new two-tier thresholds: `memoryUsedWarning`/`memoryUsedCritical` (a percentage of RabbitMQ's high watermark, or a byte size) and `diskFreeWarning`/`diskFreeCritical` (a byte size only — the management API exposes no total disk size to be a percentage of). In a cluster the worst node decides the check's status; a warning breach counts as up and opens no incident, a critical breach fails the check with a human-readable message naming the node and the number that tripped it. Metrics (memory/disk gauges, running/total node counts) are now recorded on every management-mode execution, threshold or not, so existing checks gain history for free. The dashboard form gained the missing `Mode` (AMQP/Management) and `Management Port` fields plus the four threshold inputs — management mode was previously API-only ([#382](https://github.com/fclairamb/solidping/issues/382)) ([03b34a0](https://github.com/fclairamb/solidping/commit/03b34a0514c5b71ddd7d5c0b9f7a62f965257e23))
* **checks:** **JavaScript checks can run through an SSH tunnel.** A `js` check can now carry `tunnelCheckUid`, the same way `http`/`tcp`/`websocket` and the rest already do: pick a bastion in the check's Advanced settings, or set the key directly via the API, `sp`, or a config-as-code document. `http.*`, `http.session()`, and the `tcp`/`udp`/`websocket` handles are dialed through the bastion — the target hostname is resolved on the far side, not by the worker — and a tunneled `http.<method>()` response now carries `tunneled: true`. Two things are deliberately refused rather than silently run from the worker's own network: a sub-check of a type that itself cannot be tunneled (`solidping.udp(...)`, `solidping.icmp(...)`, `solidping.dns(...)`, …), and `browser.open()`, since Chrome has its own network stack and cannot be routed through the tunnel ([#382](https://github.com/fclairamb/solidping/issues/382)) ([03b34a0](https://github.com/fclairamb/solidping/commit/03b34a0514c5b71ddd7d5c0b9f7a62f965257e23))
* **checks:** **JavaScript checks can open TCP, UDP and WebSocket connections and drive them step by step.** Three new globals — `tcp.connect()`, `udp.open()` and `websocket.connect()` — hand a script a real connection instead of a one-shot probe: connect once, write, read, decide in JavaScript what to send next, write again, close. Until now a `js` check could ask "is the port open" and "does one payload get one expected reply", and nothing else, so an entire class of target was out of reach for every check type SolidPing ships: a Redis `AUTH` followed by `PING`, where the second message only makes sense if the reply to the first was read and understood; a challenge-response handshake whose answer has to be computed from the greeting; a length-prefixed binary protocol where how many bytes to read next is in the bytes already read; a WebSocket feed where the proof the backend is alive is the one event after the two dozen that were not it. Wrapping such a target in an HTTP endpoint is not monitoring the target, and adding steps to a `tcp` check cannot branch on a reply — which is the whole reason a script is involved. Every call blocks and returns a value, exactly like `http.*` and `sleep`: there are no events, callbacks or promises to reason about. Reads accumulate `until` a delimiter, to an exact byte count, until an RE2 `pattern` matches, or take the next chunk as it arrives; bytes cross into the script as `text` or `hex`, since a JavaScript string cannot carry raw binary. TLS is one option away, with `tlsVerify` and SNI, and the connection reports the same version and cipher-suite strings a `tcp` check does. As with the `browser` global, **the target's failures come back as values** — refused (with a reachability class), unresolvable, a TLS failure, a rejected WebSocket handshake, a peer that closed, a per-call timeout **carrying the partial data read so far**, which is very often the whole diagnostic — so the script keeps the right to decide what counts as `down`. Only a transport the operator disabled, or the check's own deadline expiring mid-call, throws; the latter reports `timeout` and everything the script opened is disposed on the way out. Five connections per execution, each spending one unit of the existing 20-call budget, 200 socket actions in a budget of their own, and one shared 1 MB read ceiling ([#382](https://github.com/fclairamb/solidping/issues/382)) ([03b34a0](https://github.com/fclairamb/solidping/commit/03b34a0514c5b71ddd7d5c0b9f7a62f965257e23))
* **checks:** **`tcp` and `udp` checks can now send a real payload and wait for the reply they expect.** Completing a handshake proves a firewall forwards the port, not that the service behind it works — and the half of this that existed in the backend was invisible, substring-only, single-read and text-only. All four are fixed. `send_encoding` / `expect_encoding` take `text` (the default, so nothing stored changes meaning), `escaped` (`\r \n \t \0 \\ \xNN` — the only way a form field can express a CRLF) or `hex`, so a DNS query, an NTP request or an SNMP GET can be configured as bytes rather than approximated as text. A new `expect_pattern` takes an RE2 regex, compiled at save time so a typo is a `VALIDATION_ERROR` rather than a check that errors forever; `expect_data` keeps its exact substring meaning rather than being silently reinterpreted, and both apply when both are set. The reply is now read **until it matches** instead of once, so a banner written in two `write()`s, an answer that straddles a segment boundary, a greeting that arrives before the answer, or a UDP reply split across two datagrams all match — where before they failed nondeterministically, flapping with the network. Matching runs on the full accumulated reply (4 KB cap) instead of the 1 KB copy kept for the output field, which is a plain bug: an expected string arriving after byte 1024 could never match. A binary reply renders as `\xNN` escapes instead of the `?????` `encoding/json` made of it. Silence behind an open port is now `Timeout` with `no matching reply within 10s (0 bytes received)` rather than a generic `Down`, because "port open, service mute" is the one thing this check exists to catch. And `timeout` finally means what it says: dial, TLS handshake, write and the wait for the reply share **one** deadline, where a `timeout: 10s` check could previously run for close to 30s. The dashboard form for both types rendered host and port only, so none of this was reachable by a user; it now has a Payload & reply section with the encodings. The two UDP samples dialed `8.8.8.8:53` and `pool.ntp.org:123` without sending a byte — which cannot fail short of an ICMP port-unreachable — and now send a real DNS query and a real NTP client request and assert the answers ([#382](https://github.com/fclairamb/solidping/issues/382)) ([03b34a0](https://github.com/fclairamb/solidping/commit/03b34a0514c5b71ddd7d5c0b9f7a62f965257e23))


### Bug Fixes

* **checks:** **a JavaScript check that ran out of time now reports `timeout` instead of an error.** A script still blocked in a socket read when the check's own budget expired could surface as `script error: GoError: context deadline exceeded`, because the socket layer stops on the clock while the result was classified on the context's timer — and Go delivers timers late under load, so the two disagreed. Both now use the same test ([#387](https://github.com/fclairamb/solidping/issues/387)) ([7ccd3ea](https://github.com/fclairamb/solidping/commit/7ccd3eaca0cca094fb691fb1c79a299e65fafc4a))
* **tlsedge:** **the local-connection counter is no longer bumped after the connection is handed off**, so a caller that reads the metric straight after seeing a response can no longer observe a stale zero. The forwarding path already recorded its decision before any bytes moved; both paths now agree ([#387](https://github.com/fclairamb/solidping/issues/387)) ([7ccd3ea](https://github.com/fclairamb/solidping/commit/7ccd3eaca0cca094fb691fb1c79a299e65fafc4a))
* **docker:** **the published image now persists its data with zero env vars.** `docker run -p 4000:4000 -v solidping-data:/data ghcr.io/fclairamb/solidping` booted but kept nothing: the final stage had no `ENV` or `VOLUME`, so the SQLite database defaulted to `/app` and uploads (org logos, status-page assets, screenshots) to `/app/data/files` — both outside the mounted volume, both gone on the next `docker run`. The image now sets `SP_DB_TYPE=sqlite`, `SP_DB_DIR=/data` and `SP_FILESTORAGE_LOCAL_ROOT=/data/files` by default and declares `VOLUME /data`, pre-seeded and owned by the nonroot user (`65532:65532`) so a fresh named volume is writable on first run. The old `-e` flags keep working as overrides — Postgres users still set `SP_DB_TYPE=postgres` and `SP_DB_URL` ([#382](https://github.com/fclairamb/solidping/issues/382)) ([03b34a0](https://github.com/fclairamb/solidping/commit/03b34a0514c5b71ddd7d5c0b9f7a62f965257e23))
* **heartbeat:** **an accepted UDP heartbeat beat is now answered with `OK\n` (3 bytes), matching what TCP has always sent.** UDP replied with a bare 2-byte `OK`, so the two transports answered the same accepted beat with different bytes on the wire. If anything on your side matched the UDP reply on an exact 2-byte length or an exact `OK` (no trailing newline), loosen that comparison — it needs to accept `OK\n` now. The amplification guard (never more reply bytes than the datagram that triggered it) and the silence-on-failure behavior are unchanged ([#382](https://github.com/fclairamb/solidping/issues/382)) ([03b34a0](https://github.com/fclairamb/solidping/commit/03b34a0514c5b71ddd7d5c0b9f7a62f965257e23))
* **deps:** update github.com/chromedp/cdproto digest to 686a5c7 ([#378](https://github.com/fclairamb/solidping/issues/378)) ([48225cd](https://github.com/fclairamb/solidping/commit/48225cd8ab327673322682ed6b6607462fa96bfd))
* **deps:** update github.com/dop251/goja digest to b3fa021 ([#383](https://github.com/fclairamb/solidping/issues/383)) ([3cbcce8](https://github.com/fclairamb/solidping/commit/3cbcce8f4d7eb7780c2570ea764a81d4ab855e85))
* **deps:** update go dependencies (non-major) ([#380](https://github.com/fclairamb/solidping/issues/380)) ([0e1f3ad](https://github.com/fclairamb/solidping/commit/0e1f3ad091d430ff7fb7704d2c9ca1f5ad55b0f6))
* **deps:** update go dependencies (non-major) ([#384](https://github.com/fclairamb/solidping/issues/384)) ([46480c0](https://github.com/fclairamb/solidping/commit/46480c0eb28b6ed86edcbb35cb0a6667048182cf))


## [0.28.2](https://github.com/fclairamb/solidping/compare/v0.28.1...v0.28.2) (2026-09-14)


### Bug Fixes

* **the log output format is now selectable with `SP_LOG_FORMAT`.** The server hard-coded slog's text handler, so every deployment emitted logfmt and there was no way to ask for anything else. Behind a log collector that is a real loss: the whole record arrives as one opaque string, so `level`, `msg` and every structured attribute stay buried in the log body instead of becoming queryable fields. `json` now emits one object per record for collectors that parse stdout, `pretty` selects the colourized handler, and `text` (or its alias `logfmt`) keeps the previous behaviour and remains the default — so this changes nothing for anyone who does not set the variable. An empty or unrecognized value falls back to `text`: a typo must not cost an operator their logs. Enabling OTel log export would previously have ignored the choice silently, because that fanout path carried its own second copy of the text handler; both paths now go through one handler constructor ([#374](https://github.com/fclairamb/solidping/issues/374)) ([17bb66a](https://github.com/fclairamb/solidping/commit/17bb66a712a108d07efcc9f8c6ff1c530be7686a))
* **dash0:** **a click could silently do nothing in the moment just after a dialog closed.** Radix keeps a dismissed modal mounted until its exit animation finishes, and for those ~200ms the full-screen overlay is still the hit-test target for the entire page while the layer that closed it still swallows a re-open. One flow landed in that window every single time: a mutation dialog closes at the same instant its list refetch resolves, so the row that was being waited for appears — looking completely interactive — while the modal that is visually gone still owns the pointer. Clicking a row action right then did nothing at all, with no feedback; clicking again worked. That reads as the UI feeling janky rather than as a bug, which is how it survived unnoticed. Dismissed modals now unmount synchronously, so the window no longer exists — shortening the animation would only have made it rarer. Enter animations are untouched, and the fix covers every dialog, alert dialog and sheet in the dashboard rather than the one page the symptom was found on ([#375](https://github.com/fclairamb/solidping/issues/375)) ([b049bc7](https://github.com/fclairamb/solidping/commit/b049bc7888765811dd5c972a5c229dd4d54cdc3f))
* **checks:** **the `docker` check and container discovery now need Docker API 1.40 or newer** — Docker 19.03, released in 2019, up from the previous floor of 1.24. This is a consequence of moving onto the split Go client Docker 29 replaced its own with, which was the only way off four unpatched security advisories in the retired module; API version negotiation still runs, so Podman and every currently-supported daemon are unaffected, and only a pre-2019 daemon would stop being reachable. Behaviour is otherwise unchanged: same connection options, same check outputs ([#373](https://github.com/fclairamb/solidping/issues/373)) ([1bf37ed](https://github.com/fclairamb/solidping/commit/1bf37ed217d65e09dd7d1c3963a3b9850c926b0c))
* **deps:** **all seven open security advisories are cleared** — one critical, three high, three medium. `getkin/kin-openapi` 0.142.0 → 0.144.0 closes a critical fail-open authentication bypass in `ValidationHandler.Load()`, which defaulted to a no-op authentication function, and an unauthenticated nil-pointer panic in `openapi3filter` on a `content` parameter whose media type carries no schema. `russellhaering/goxmldsig` 1.4.0 → 1.6.0 closes a loop-variable capture in `validateSignature` that allowed a signature bypass. The four `docker/docker` advisories could not be closed by a version bump at all: that module stopped publishing Go modules at v28.5.2 and none of the four has a patched release at or below it, so the client was migrated to the split modules Docker 29 replaced it with — `moby/moby/client` v0.6.0 and `moby/moby/api` v1.56.0 — which was the only route off the vulnerable code ([#373](https://github.com/fclairamb/solidping/issues/373)) ([1bf37ed](https://github.com/fclairamb/solidping/commit/1bf37ed217d65e09dd7d1c3963a3b9850c926b0c))

## [0.28.1](https://github.com/fclairamb/solidping/compare/v0.28.0...v0.28.1) (2026-09-13)


### Bug Fixes

* **ci:** **v0.28.0 published no `sp` image, despite its changelog promising one.** The `Publish the sp CLI` job asked buildx for `linux/amd64,linux/arm64` without ever setting Buildx up, so it ran on the default `docker` driver — which cannot build a multi-arch image at all — and failed with `Multi-platform build is not supported for the docker driver`. The four release archives and the main server image were unaffected and did publish; only `ghcr.io/fclairamb/solidping/sp` was missing. `Dockerfile.sp`'s builder stage is now also pinned to `--platform=$BUILDPLATFORM`: it already cross-compiles via `TARGETOS`/`TARGETARCH`, so without that pin the arm64 target ran `go mod download` and the compile under QEMU emulation to produce exactly the same binary, minutes slower ([#371](https://github.com/fclairamb/solidping/issues/371)) ([e0023b0](https://github.com/fclairamb/solidping/commit/e0023b0ecb591420d0e105c0dbc963ff5530cf03))
* **cli:** **`sp --version` reported `1.0.0` on every build ever shipped.** `cmd/sp` hard-coded that string and never imported `internal/version`, so all four `-X …internal/version.Version=` ldflags the release workflow passes were inert — the published v0.28.0 archives report `1.0.0` too. It now reports the stamped version, and `dev` when built without one ([#371](https://github.com/fclairamb/solidping/issues/371)) ([e0023b0](https://github.com/fclairamb/solidping/commit/e0023b0ecb591420d0e105c0dbc963ff5530cf03))

## [0.28.0](https://github.com/fclairamb/solidping/compare/v0.27.1...v0.28.0) (2026-09-13)


### Features

* **checks:** **a `js` check can now drive a real browser.** A new synchronous `browser` global — `goto`, `fill`, `click`, `press`, `waitFor`, `text`, `evaluate`, `url`, `cookies`, `screenshot` — backed by the same headless Chrome the `browser` check already uses. Until now the two check types split the one workflow every synthetic-monitoring buyer asks for and neither could complete it: the `browser` check loads a page and matches a keyword but cannot click or type, and the `js` check has the logic, secrets and HTTP client but no DOM, so a JavaScript-driven login was out of reach for both. A script can now log in through the real form, wait for the app to render, and hand the browser's cookies to `http.get` for the authenticated call. One page per execution, 100 browser actions, and `evaluate` as the escape hatch — deliberately not Playwright, and no Node runtime. Target-side failures **return** `{ ok: false, error }` so a login button that never renders reads as `down`; only infrastructure failures throw, so "our Chrome sidecar is down" stays `error` and does not page anyone. A script that opens a browser inherits the browser check's 1m period floor ([#365](https://github.com/fclairamb/solidping/issues/365)) ([6366c7c](https://github.com/fclairamb/solidping/commit/6366c7c40a7448cb79b2b5342c47b2ff12e2086e))
* **tests:** **the Postgres-backed Go test layer now runs on every pull request.** Both `make test` and CI invoked `go test -short`, under which 72 files across 21 packages self-skip — every `*_postgres_test.go` included — so the only database CI had ever exercised was SQLite. That is exactly how an org-parameters key pattern shipped that returned HTTP 500 on Postgres through three clean review rounds. A new `backend-postgres` job runs the layer non-short with `-p 1`, and `SP_TEST_REQUIRE_POSTGRES=1` turns "embedded Postgres would not start" into a failure instead of a silent skip, because a job that can be green while proving nothing reproduces the original bug. `make test` stays fast and `-short`; the live-network and Docker suites move behind a `slowtests` tag on a nightly ([#365](https://github.com/fclairamb/solidping/issues/365)) ([6366c7c](https://github.com/fclairamb/solidping/commit/6366c7c40a7448cb79b2b5342c47b2ff12e2086e))
* **checks:** **`POST /orgs/:org/checks/validate` now accepts a whole config-as-code document**, JSON or YAML, and answers with every problem it can find rather than the first. Each issue carries a stable machine `code` — `REGION_FORMAT`, `UNKNOWN_TYPE`, `INLINED_CREDENTIAL`, `DUPLICATE_SLUG`, `UNRESOLVED_SECRET_REF` and a dozen more, published as a closed set — so a CI job can branch on the code and allow-list the classes it accepts instead of pattern-matching English. The route is **member-level for a document**: validating writes nothing, and a pipeline that only asks "is this file valid?" should not need a token that can delete checks. Needing one is the structural reason third parties kept their own re-implementations of these rules, and why those drifted — one organization's validator reported 197 problems on that organization's own export, 183 of them a region spelling and 12 of them check types the validator predated. The single-check form of the same route is unchanged and keeps the write floor it always had; `?plan=true`, which returns the reconcile plan alongside the issues, needs admin. `/import`, `/apply` and `/export` remain admin-only
* **checks:** **a dry run can finally prove that nothing would change.** `import`/`apply` (and the "migrate from…" converters) now report an `unchanged` action and counter per check: `created=0 updated=0 deleted=0 unmanaged=0` with N `unchanged` is the machine-readable "this file matches the instance". Until now every matched slug counted as an update whether or not anything moved, so re-importing a file that was byte-for-byte the current export answered `created=1 updated=482` — the one question config-as-code exists to answer had no answer short of a client-side diff, and every tool that built one drifted from the server. An `update` entry now also names the fields that move, as `changes: [{field, from, to}]`, with secrets and any `${param:…}`/`${env:…}` reference masked so a plan pasted into a ticket never publishes a credential. The comparison is made on the normalized effective configuration and through the exporter's own code, so the folded `@paris` and the long `@acme/paris` are the same region, `expectedStatus` and `expectedStatusCodes` are reconciled, and document defaults never count as a change. Two honest limits are reported rather than glossed: a document that **inlines** a secret is shown as a masked update, because the stored value lives in an encrypted column a dry run must not open; and `escalationThreshold`, which the export carries but no write request accepts, is reported as a difference with a warning saying it cannot be applied, rather than being called `unchanged` for a file that genuinely differs
* **cli:** **`sp` is downloadable.** Every release now publishes prebuilt binaries for macOS and Linux on Intel and ARM, with checksums, plus a `ghcr.io/fclairamb/solidping/sp` image carrying the CLI alone. `sp checks validate config.yaml` is the validator for a SolidPing config file: it runs the server's own document rules offline — no token, no network — so it cannot fall behind the server the way a re-implementation must. Release `v0.27.1` published zero assets, so a GitHub Actions job could not obtain it at all, which is precisely why third parties kept maintaining Python validators instead
* **cli:** `sp checks diff` now asks the server for the reconcile plan instead of text-diffing two documents, so it prints one row per check — `create`, `update` with the fields that move, `unchanged`, `delete`, `unmanaged` — and its exit code reflects the server's own comparison rather than a client-side normalizer. The 0 / 1 / 2+ contract is unchanged. `--text` renders the old textual diff, and is also what happens automatically when the caller cannot compute a plan (plans are admin-only)
* **server:** campaign links under /demo carry utm_source ([#363](https://github.com/fclairamb/solidping/issues/363)) ([3142588](https://github.com/fclairamb/solidping/commit/31425888456fb5eae2974b51486832df08041e1a))


### Bug Fixes

* **checks:** **a browser check's screenshot never reached the incident.** The capture was taken at quality 90, which makes `chromedp` emit **JPEG**, and was carried in a field named `PNG`; the attachment store sniffs the bytes rather than trusting its caller, so it refused every one of them with `screenshot attachments must be image/png`. The feature was not mislabelled, it was silently dead — no screenshot has ever been stored. Captures are now WebP, the format travels with the bytes instead of being assumed, the store accepts PNG/JPEG/WebP and still fails closed on anything else, and the stored filename takes the extension of what was actually sniffed. That last part also fixes a second defect found alongside it: every deported-agent upload, traceroute JSON included, was being stored as `.png`. Because the store always failed closed, no mislabelled row can exist and there is nothing to migrate ([#365](https://github.com/fclairamb/solidping/issues/365)) ([6366c7c](https://github.com/fclairamb/solidping/commit/6366c7c40a7448cb79b2b5342c47b2ff12e2086e))
* **checks:** **an unrelated edit to a check with map-shaped secrets no longer fails validation.** The placeholder injected for a secret the server cannot see was always a plain string, so renaming a check — or bumping its timeout — on a region-sealed check carrying `secretHeaders` (HTTP), `secretMetadata` (gRPC) or `secrets` (JS) was rejected with a `VALIDATION_ERROR` naming a field the request never touched, and no edit the operator could make would satisfy it. The same defect broke dry-running an organization's own export of an ordinary encrypted HTTP check. The placeholder is now shaped from the checker's own config type rather than a list of key names, so a fourth map-shaped secret field cannot reintroduce it ([#365](https://github.com/fclairamb/solidping/issues/365)) ([6366c7c](https://github.com/fclairamb/solidping/commit/6366c7c40a7448cb79b2b5342c47b2ff12e2086e))
* **system:** **`PUT /system/parameters/:key` validates the key instead of letting Postgres answer.** An uppercase letter, a space, a slash or a quote reached a `CHECK` constraint and surfaced as a raw `500 INTERNAL_ERROR` quoting SQLSTATE 23514 — and on SQLite, which carries no such constraint, the very same request returned `200` and stored the row, so the bug was invisible to anyone developing on the default database. The key is now validated in the application layer, so both engines answer identically: `400` with `VALIDATION_ERROR` and the field `key`, matching what the org-scoped parameters route has always returned ([#365](https://github.com/fclairamb/solidping/issues/365)) ([6366c7c](https://github.com/fclairamb/solidping/commit/6366c7c40a7448cb79b2b5342c47b2ff12e2086e))
* **cli:** **`sp checks validate --output json` changed shape.** Each issue was previously serialized with Go field names — `{"Where": …, "Message": …}` — and is now `{"slug", "field", "code", "message"}`, matching the new `POST /checks/validate` document response and adding the stable `code` a CI job branches on. Anything parsing the old keys must be updated; the text output gains the code and the field name on each line
* **checks:** creating (or importing) a check with no `period` now stores that type's own default instead of a flat 1 minute regardless of type. `ssl`, `domain`, `dnsbl`, `js` and `browser` each declare their own minimum interval (1h, 6h, 15m, 30s, 1m) and a default above it (6h, 24h, 1h, 1m, 5m); a create that omitted `period` for one of these used to land below the type's own floor — a value the same server would refuse if you had typed it explicitly — and so `GET /checks/export` produced a document that `POST /checks/import` rejected with `period for ssl checks must be at least 1h`. `POST /checks/validate` now resolves the same effective period as `POST /checks`, so a validate response can no longer describe a different check than what create would actually write. **Existing rows are backfilled**: an `ssl`/`domain`/`dnsbl` check still at the flat 1-minute value nobody asked for is raised to its type's own default; any other below-floor period — one an operator or an earlier import genuinely set — is left exactly as it is
* **checks:** **a `secrets: stripped` export no longer carries a live ingest token.** An `email` check's only config key is `token` — the local part of its inbound address, `<token>@<domain>` — and whoever knows it can mail that address and mark the check up. It is deliberately not a stored secret (inbound mail is matched by querying that column), but the exporter stripped only stored secrets, so the 48-character token was written verbatim into the exported document, and a second time on any `smtp` check whose `delivery_to` pointed at that inbox. The same applied to a heartbeat check's ping token. Export redaction is now its own per-check-type declaration — "public at rest, never exported" — and nothing is lost on the way back: re-importing a document that omits one of these values keeps the value the check already had, and an omitted `delivery_to` is rebuilt from the `delivery_check_uid` the document still carries. **If you have committed an export produced by an earlier version, treat the tokens in it as disclosed**; there is no rotation endpoint for email checks yet, so the way to replace one today is to recreate the check
* **checks:** a check can no longer end up with a blank name. `POST /checks` and `PATCH /checks/:uid` accepted `"name": ""` because the validation treated an empty string as a value, and a check type that derives no name of its own (tcp, udp, icmp) stored no name at all. Either way the exporter omitted the `name` key and the resulting document failed its own import with `missing required key 'name'` — a file the server produced that the server would not read back. A blank name is now refused with a `VALIDATION_ERROR` on the `name` field, a check created from a target alone is named after its slug (which is what the dashboard already displayed for it), and a migration fills in the existing rows. **Operators upgrading a development database that already ran an earlier draft of the v0.28.0 migration must RESET it** — `SP_DB_RESET=true`, or delete the SQLite file — and must **not** run `solidping migrate repair`: repair records the new checksum without running anything, which would leave the nameless checks in place while every later check reported the migration as applied
* **checks:** importing checks is honest about what it did. Three defects in `POST /orgs/:org/checks/import` lined up to produce the worst possible outcome on one real 47-check import: a dry run that said "all good", a real run that said "nothing happened", and an organization that silently gained 47 half-configured checks. All three are fixed. **`?dryRun=true` now validates everything the real run validates** — label keys and values, the check type's own config rules, regions, period and alerting bounds, and your plan's check quota counted across the whole document — instead of stopping as soon as it had decided which entries were new. It still writes nothing, and it now returns the same `created` / `updated` / `errors` the real run would, with the same per-entry messages. Where a dry run provably cannot reproduce something (a concurrent create claiming a slug before you press go; a check whose stored config holds encrypted or region-sealed credentials, whose config the real update validates merged with those stored secrets), the response says so in a new `caveats` array rather than leaving you to find out. **A failed entry no longer leaves a check behind.** A check is written before its labels are; when anything after that insert failed, the row stayed, was reported in `errors`, and was not counted — so the response read `created: 0` while 47 checks existed. The check is now removed when it cannot be completed, its slug is released so re-running the corrected document works, and no `check.created` event is emitted for it. In the one case where the cleanup itself fails, the entry is reported with `state: "created-incomplete"` naming the slug that really does exist — never silently as zero. The response's long-declared-but-never-set `skipped` field now has a meaning too: entries whose `dependsOn` edges were not applied
* **checks:** there is now one label key rule, and every layer agrees on it: lowercase, starting with a letter, 3 to 51 characters, letters, digits and hyphens — `^[a-z][a-z0-9-]{2,50}$` — with values that are non-empty and at most 200 characters. It is the rule PostgreSQL, the dashboard and status-page selectors have always enforced. The import and manifest validator used a laxer one of its own that accepted two-character keys, leading digits and dots, so a document with a key like `os` or `k8s.cluster` passed validation and then failed at write time with a raw database error: `failed to create label: failed to create label: ERROR: … violates check constraint "labels_key_check" (SQLSTATE=23514)`. Those keys are now refused up front, by a message naming the key and the rule, as a `400 VALIDATION_ERROR` on `POST /checks` and `PATCH /checks/:uid` and as a per-entry error on import — and no database wording reaches you under any circumstances. **This is a behaviour change for SQLite deployments**, which until now had no such constraint and accepted keys PostgreSQL could never store. A migration brings SQLite onto the same rule; any existing label whose key does not match it is dropped, because it is a label PostgreSQL could not hold and nothing will create again. If you author label keys through the dashboard you are unaffected — it has always enforced this rule
* **checks:** **the reserved config-as-code label changed from `solidping.io/managed` to `solidping-managed`.** That key contains a dot and a slash, which the label key rule above has never permitted, so `POST /checks/apply` and every "migrate from…" importer — Better Stack, Gatus, Uptime Kuma, UptimeRobot — were in fact broken on PostgreSQL and only appeared to work on SQLite. Existing SQLite installations have their labels renamed by the migration, so a manifest keeps its managed scope across the upgrade and nothing is adopted or deleted by surprise. If you filter or search checks on `solidping.io/managed`, switch to `solidping-managed`
* **deps:** update github.com/dop251/goja digest to fabc3b8 ([#364](https://github.com/fclairamb/solidping/issues/364)) ([139541f](https://github.com/fclairamb/solidping/commit/139541f79910964430568084468d463b297a53b9))
* **deps:** update go dependencies (non-major) ([#359](https://github.com/fclairamb/solidping/issues/359)) ([1cd404c](https://github.com/fclairamb/solidping/commit/1cd404c79f019f78a2e2f7a3ba7e2fc226253be2))
* **deps:** update module github.com/aws/aws-sdk-go-v2/service/s3 to v1.113.1 ([#366](https://github.com/fclairamb/solidping/issues/366)) ([22e2e65](https://github.com/fclairamb/solidping/commit/22e2e65da4a776268fdc889f14fc68f836d20e50))
* **deps:** update module go.mongodb.org/mongo-driver/v2 to v2.9.1 ([#361](https://github.com/fclairamb/solidping/issues/361)) ([37c55f9](https://github.com/fclairamb/solidping/commit/37c55f9cf99a6da9f96588a2f2a3af5161758520))

## [0.27.1](https://github.com/fclairamb/solidping/compare/v0.27.0...v0.27.1) (2026-09-09)


### Features

* **dash0:** the dashboard now lives at **`/d`** and public status pages at **`/s`**. The old
  addresses carried a `0` that only ever meant "the rewrite, not the original" — noise in every
  URL anyone saw, typed, read down a phone or pasted into a chat, and eight characters of it in
  a status-page link a customer's readers are meant to bookmark.
  `solidping.io/dash0/orgs/acme/checks` is now `solidping.io/d/orgs/acme/checks`, and
  `status.acme.com/status0/acme/main` is `status.acme.com/s/acme/main`. **Nothing you have
  already sent stops working**: `/dash0` and `/status0` answer a permanent redirect onto the new
  addresses, keeping the rest of the path and the query string exactly as they were, and they
  will keep doing so — there is no sunset date. That covers notification emails sent months ago,
  bookmarks, links in Slack and Teams, the marketing site, and search-engine results. On a
  customer's own status-page domain the same redirect applies to `/status0`, while both `/dash0`
  and `/d` are refused there, because a status page must never walk its readers into the
  SolidPing dashboard. Browser notifications need one extra step and take it themselves: a push
  subscription is tied to the address the service worker was registered under, so the dashboard
  retires the old registration on first load and re-subscribes, replacing the stored
  subscription rather than leaving a dead one behind
* **auth:** the sign-up form now offers every sign-in provider the login page does. On the
  backend there has never been a separate "sign up with Google" — the first time a provider
  hands back an identity we have not seen, the account is created there and then, so
  "Continue with GitHub" on a first visit **is** registration. The only place to click it,
  though, was a page headed "Sign in", reachable from a small "Already have an account?" link
  at the bottom of the sign-up form — so a visitor arriving from the marketing site either
  worked that out or typed a password they never wanted. The same brand-iconed buttons now sit
  above the name/email/password fields on the sign-up page. Two deliberate differences from the
  login page: no "last used" shortcut, because someone on the sign-up page is telling you they
  are new; and no passkey button, because enrolling a passkey needs an account to attach it to
* **dash0:** the organization members list now shows when each member was last seen, and
  whether it was a person or a credential. The table previously showed only a **Joined** date,
  which says nothing about whether someone still uses SolidPing — the question an admin
  actually has before reclaiming a seat, chasing an unverified paging contact, or working out
  whose automation is still running. The new **Last seen** column shows the more recent of two
  separately tracked signals, with a small icon for which one it was: a dashboard session, or
  an API credential (a personal access token, or an OAuth grant used by the CLI or an MCP
  client). They are kept apart on purpose. Merged into one number, a departed colleague whose
  nightly cron job still runs reads as simply "active"; kept apart, they read as what they are
  — "no dashboard since March, token used last night". A token that was minted and never used
  does not count as access, and a member who has never signed in and holds no token reads
  "Never" rather than showing an empty cell
* **dash0:** on the super-admin activation funnel, an organization's name is now a link
  straight to that organization's audit log, instead of plain text you had to copy and paste a
  slug out of


### Bug Fixes

* **reports:** a brand-new organization is no longer emailed a weekly uptime report covering a
  week that closed before it existed. One account received a report 57 minutes after signing
  up: no data, "All checks (0)", for a week that had ended two days before the organization
  was created. Two separate causes, both in the scheduled sweep rather than in the report
  builder. The sweep mailed every recipient without first asking whether the schedule's scope
  resolved to any checks at all, so an organization with none — or a schedule pinned to an
  empty group — was mailed "no data" every period. And because a new schedule has no record of
  a previous run, the first period it claimed was simply whichever one had just closed, which
  for a new account can predate the account. Both cases are now skipped, and deliberately
  skipped *after* the period is marked as run, so a suppressed period is consumed rather than
  re-evaluated every hour for the life of the schedule. Asking for a test send still delivers
  the report, empty or not — that is a deliberate request to see what it looks like
* **deps:** update go dependencies (non-major) ([#354](https://github.com/fclairamb/solidping/issues/354)) ([b82ae73](https://github.com/fclairamb/solidping/commit/b82ae7313f6f4b84be0f47b459f0f9153c7348ff))


### Miscellaneous Chores

* the legacy dashboard application has been removed. A second, long-dead copy of the dashboard
  was still compiled into every build and still served as the fallback for **any** address that
  matched nothing else — so a typo'd URL, or a link to a page that no longer exists, quietly
  rendered the *old* dashboard's shell and answered `200` to search engines rather than saying
  "not found". Unmatched addresses now answer a plain 404. Builds are one stage shorter as a
  result
* **dash0:** the hosted dashboard now records session replays, fully masked, to answer one
  question the event stream cannot: where a first-run user stalls before creating their first
  check. Every replay is captured with all text and all input values masked, so what is stored
  is layout, scrolling, cursor movement and which control was clicked — never a check name, a
  monitored URL, an incident, or anything typed. That keeps replay inside the same promise the
  rest of the analytics configuration makes: SolidPing learns how its interface is used, never
  what a customer monitors. As before, none of this runs unless analytics is configured at all,
  which a self-hosted installation has to opt into


## [0.27.0](https://github.com/fclairamb/solidping/compare/v0.26.1...v0.27.0) (2026-09-08)


### Features

* **demo:** the live demo now has an address you can say out loud:
  **`https://solidping.io/demo`**. The canonical link was
  `https://solidping.io/dash0/login?demo=true` — fine to click, poor to print, to type, or to
  read down a phone, and one wrong character (`/dash0/login/?demo`, say) quietly dropped the
  visitor on an ordinary login form with no sign that anything had been missed. `/demo` itself
  used to be nothing at all: it matched no route and fell through to the dashboard's catch-all,
  which answered 200 with an application shell that had no idea what had been asked for. It now
  redirects to that same canonical address, so every existing rule about the flag — which
  organization you land in, what happens when you already hold a session — applies unchanged.
  The shortcut exists only while the demo is switched on (`SP_DEMO_ENABLED`): a self-hosted
  install without one behaves exactly as it did before, rather than redirecting into a login
  page that then shows an ordinary form. The redirect is deliberately temporary rather than
  permanent, so switching the demo off takes effect on the very next request instead of
  lingering in visitors' browser caches. On a customer's own status-page domain `/demo` is
  refused, for the same reason `/dash0` already is — a status page must never bounce its readers
  into the SolidPing dashboard ([#353](https://github.com/fclairamb/solidping/issues/353))
  ([58551a6](https://github.com/fclairamb/solidping/commit/58551a6e1b20354a90e8e4a23e4e02748c2843bc))


### Bug Fixes

* **deps:** update go dependencies (non-major)
  ([#349](https://github.com/fclairamb/solidping/issues/349))
  ([9dfe4fd](https://github.com/fclairamb/solidping/commit/9dfe4fd8d5961b598d12f843c62c719c32ab8caa))
* **deps:** update go dependencies (non-major)
  ([#352](https://github.com/fclairamb/solidping/issues/352))
  ([b7575d0](https://github.com/fclairamb/solidping/commit/b7575d06a7b51a7643029e93432c6521922be038))
* **deps:** update module golang.org/x/term to v0.46.0
  ([#351](https://github.com/fclairamb/solidping/issues/351))
  ([acbe8ed](https://github.com/fclairamb/solidping/commit/acbe8ed38e4e563d5803c6ccfeb3f86d45c505d9))

## [0.26.1](https://github.com/fclairamb/solidping/compare/v0.26.0...v0.26.1) (2026-09-08)


### Bug Fixes

* **dash0:** landing on an organization you cannot use now takes you to one you can, instead of
  a dead end. Following a link, a bookmark or an old email to an organization you are not a
  member of used to answer 403 on every request and show "Permission Denied" — whose only button
  linked back to the same organization you could not reach. You are now sent to your own
  organization (the one this browser used last, else your first membership) with a short note
  saying so, and to the "no organization" screen only if you genuinely have none. Administrators
  with cross-organization access are unaffected.
* **demo:** entering the live demo from another organization's login page no longer strands you
  in *that* organization. The "Try the live demo" button raced its own sign-in — whichever
  navigation committed last won, and the losing one left you on an organization the demo account
  is not a member of, staring at Permission Denied. A returning visitor who still held a demo
  session hit the same wall just by opening an ordinary login link, with no race involved.
* **auth:** signing in with a two-factor code now returns the same information as every other
  way of signing in. It was the one login path that omitted the caller's organization list,
  which briefly read as "this account belongs to no organization" and could flash the
  no-organization screen on the way to the dashboard.
  ([#346](https://github.com/fclairamb/solidping/issues/346))
  ([0defd69](https://github.com/fclairamb/solidping/commit/0defd69b28c3065d13a26d0de11dda299aa28e6b))

## [0.26.0](https://github.com/fclairamb/solidping/compare/v0.25.1...v0.26.0) (2026-09-08)


### Features

* **auth:** keep the campaign that produced a signup
  ([#342](https://github.com/fclairamb/solidping/issues/342))
  ([1e46764](https://github.com/fclairamb/solidping/commit/1e4676497a6458b1932f2d779372f121c8cc4fac))


### Bug Fixes

* **demo:** the live demo's deep link now works from every address anyone would naturally write,
  and wins against a session you already have. `?demo=true` was only honoured on an
  organization-scoped login page (`/dash0/orgs/default/login?demo=true`) — the link that reads
  naturally, **`https://solidping.io/dash0/login?demo=true`**, dropped the flag and landed on an
  ordinary login form, as did `/dash0/?demo=true` and `/dash0/orgs/<anything>?demo=true`. All
  four now enter the demo on load, `1` and `true` alike, whatever organization the path happens
  to name. And the flag now outranks an existing session: following a demo link while signed
  into your own organization used to leave you in *your* dashboard, and following it while
  already in the demo dropped you on an organization the demo account is not a member of — a
  permission-denied page. Now the first re-enters the demo (your previous session is replaced,
  which is what the link asks for) and the second simply takes you there without signing in a
  second time. The canonical link is published in the documentation
  ([Try the live demo](https://solidping.io/docs/#try-the-live-demo))
* **checks:** saving a check no longer rewrites its notification channels when you did not
  change them. Every save issued a "replace the bindings" call carrying exactly what was already
  stored — invisible for most people, but in the live demo that route is deliberately closed, so
  the no-op write was refused and took the whole edit down with it: renaming a check you had
  just created showed a red "this is the shared read-only live demo" toast and left you stuck on
  the form, *even though the rename had gone through*. The write now happens only when the
  selection actually differs, and a demo visitor is no longer offered the notification and
  dependency pickers they would only be refused. Editing a check you created in the demo now
  behaves like editing any other check
* **demo:** the shared live demo's write refusal is now a single, localized message instead of
  three different costumes of the same English sentence. It used to surface as an untranslated
  blue toast on some pages, a second red banner underneath it on the check form, and a separate
  red toast on the status-page section dialog — and its wording ("editing your own checks is
  allowed") contradicted what a visitor saw when the server actually refused for *ownership* of
  a seeded check. There is now exactly one toast, translated into the dashboard's language, and
  the wording covers both cases. The check edit page also no longer lets a visitor fill out a
  form for a check they cannot save — it shows the same explanation and a Clone button, the way
  the check's detail page already did
* **dash0:** the dashboard is now translated throughout. Around 500 strings across 55 components
  and pages still rendered English inside an otherwise French, German or Spanish dashboard: most
  of the check form (its title and type picker, and the database, mail, game, web, ClickHouse,
  infrastructure, messaging and network panels, which had no translations at all), the incident
  page's status-update, notification and "Published on" cards, the whole status-page incident
  editor, the standalone status-update form, the account device and OAuth consent pages, the
  status-page and integration forms, the notification detail page, the sidebar and the dashboard
  tiles. Relative timestamps ("just now", "3d ago") were English everywhere, as were the values
  in an incident's notification history and the state badge on a published incident, which
  printed its raw value ("investigating", "monitoring") whatever language you were in. A further
  129 strings looked translated but were not: they carried an inline English fallback and no
  entry in any locale file, so every language got the English — the private locations feature
  was entirely in that state. Labels that appear both in a picker and on a badge now come from
  one shared helper, so the two can no longer disagree, and a value from a newer server renders
  readably instead of leaking a translation key. A new test fails the build if a string is left
  untranslated that way again ([#344](https://github.com/fclairamb/solidping/issues/344))
  ([a4ed4ff](https://github.com/fclairamb/solidping/commit/a4ed4fffa5302f110a8d5bc3057de7bbbd7f6fa3))

## [0.25.1](https://github.com/fclairamb/solidping/compare/v0.25.0...v0.25.1) (2026-09-07)


### Bug Fixes

* **deps:** update github.com/dop251/goja digest to 70ad66e
  ([#338](https://github.com/fclairamb/solidping/issues/338))
  ([7bae0fe](https://github.com/fclairamb/solidping/commit/7bae0fed144ed1a0e9479a6a85278ebf84a69321))
* **onboarding:** the organization offered to a brand-new account on the "you have no
  organization yet" screen now takes its **address** from the person's first name instead of
  from the sentence in the name field. "Florent's organization" was becoming
  `florents-organizatio` — the display sentence run through the 20-character address cap — and
  in French, German or Spanish the boilerplate led and the *name* was what got cut, so
  `L'organisation de Florent` and `L'organisation de Florence` both landed on
  `lorganisation-de-flo`, the second with a collision suffix on top. A first name in a non-Latin
  script disappeared from the address altogether. The proposal is now simply `florent`: it is
  what the "Will be reachable as …" line shows before you click, and what the Advanced field
  starts from if you want to change it. The organization's display name is untouched — it is
  only the address that was wrong. For API clients, `POST /api/v1/orgs` gains an optional
  `slugBase`: unlike `slug`, which is still taken literally and still answers 409 when it is
  already claimed, `slugBase` is a hint the server normalizes and numbers on collision, so
  accepting the proposed organization can never produce an error the newcomer cannot act on
  ([#341](https://github.com/fclairamb/solidping/issues/341))
  ([83e6e27](https://github.com/fclairamb/solidping/commit/83e6e27954695e09cafa69d345b74663c3d791cc))

## [0.25.0](https://github.com/fclairamb/solidping/compare/v0.24.0...v0.25.0) (2026-09-06)


### Security

* **auth:** the **viewer** role is now genuinely read-only. It was offered in the members list,
  in invitations and in membership-request approvals as the read-only tier, and an admin who
  granted it reasonably believed the member could look but not touch — but nothing in the
  request path told `viewer` apart from `user`. Every state-changing endpoint registered under
  `/api/v1/orgs/:org/…` was open to a viewer exactly as it was to a full member: creating and
  deleting checks, acknowledging, snoozing and **resolving** incidents, commenting on them,
  editing notification integrations and channels, publishing to the public status page, sending
  test reports, deleting file attachments, cancelling background jobs, and minting
  Slack/Discord/Teams install links. Nothing ever answered 403, so there was nothing to trip
  over. A single floor now sits under every one of those routes and refuses anything below the
  `user` role with `403 FORBIDDEN`; the dashboard already renders that as "Permission Denied".
  Two things a viewer legitimately owns are deliberately still writable: their **own**
  notification contacts, routes and verification (choosing where *they* get paged changes
  nothing for anybody else) and their **own** API token — which inherits their role, so it can
  automate reading and nothing more. Incident actions are deliberately *not* exempt:
  acknowledging or resolving changes what the whole team is paged about. A team that wants
  someone to ack incidents gives them `user`. The rule is read from the member's current role
  rather than from the token they are holding, so demoting somebody takes effect on their very
  next request instead of at their next sign-in, and a personal access token minted while they
  were a `user` stops writing at the same moment. The **MCP server** gets the same floor: its
  tool calls never pass through the REST middleware, so a full-scope MCP token belonging to a
  viewer could otherwise still have created a check. **If you have been relying on viewers being
  able to write, that stops working with this release — move those members to `user`.**


### Features

* **demo:** SolidPing now has a **public live demo** you can hand a prospect: a real
  organization on the production service, signed into with one click from the login page, with
  weeks of history across the real multi-region fleet, a status page, SLOs and an escalation
  policy already firing. Visitors can do the one thing that matters — create a check and watch
  results arrive — and edit or delete the checks they created, and nothing else; everything they
  did not create is untouchable, and every other write is refused. Their checks are cleaned up
  after an hour, and notifications from the demo go to an internal sink rather than to anybody.
  The catalogue only ever probes SolidPing's own endpoints, never a third party's. It is **off
  by default** (`SP_DEMO_ENABLED`), so a self-hosted install is unaffected until it is switched
  on ([#336](https://github.com/fclairamb/solidping/issues/336))
  ([1057376](https://github.com/fclairamb/solidping/commit/1057376564f8eb577d93345819454f4d9a28a928))
* **dash0:** the login page's footer says what it is and leads somewhere. It rendered a bare
  version number as plain text, so a visitor who wanted to know what SolidPing is, or what
  changed in the release they are looking at, had to leave and search. It now reads **SolidPing
  v0.25.0**, with the name linking to the product site and the version to this changelog
  ([#336](https://github.com/fclairamb/solidping/issues/336))
  ([1057376](https://github.com/fclairamb/solidping/commit/1057376564f8eb577d93345819454f4d9a28a928))

## [0.24.0](https://github.com/fclairamb/solidping/compare/v0.23.1...v0.24.0) (2026-09-06)


### Features

* **onboarding:** an account that has just been created, and that no existing organization
  admitted automatically, is now offered an organization of its own rather than being pointed at
  the platform's `default` one. The create form arrives pre-filled with a proposal — "Alice's
  organization" when the account has a name, a friendly two-word name when it does not — and the
  URL slug has become optional: leave it alone and the server derives one from the name. Joining
  an existing organization is still offered, below, as the secondary choice it usually is for
  someone arriving on their own. Nothing about either is locked: the name is a starting point,
  and the slug can still be set by hand
  ([#333](https://github.com/fclairamb/solidping/issues/333))
  ([97f772c](https://github.com/fclairamb/solidping/commit/97f772c114dc3f66a4d0749128da9c13e5978c65))
* **onboarding:** on a SaaS deployment, signing in with Google (or any other provider) as a
  brand-new account no longer files a join request against the operator's own organization. The
  newcomer used to be told their sign-in had succeeded but that `default` had not admitted them
  yet — an organization they never chose and whose admins had never invited them — while the
  operator collected join requests from every stranger evaluating the product. Self-hosted
  installs are deliberately unchanged, because there `default` is usually the one real
  organization and a colleague's sign-in *should* ask its admins for access
  ([#333](https://github.com/fclairamb/solidping/issues/333))
  ([97f772c](https://github.com/fclairamb/solidping/commit/97f772c114dc3f66a4d0749128da9c13e5978c65))
* **docs:** the product tour's video has been re-recorded against the current dashboard, having
  been cut a month earlier and drifted well behind the UI it claimed to show. It is also simply
  a better demo: a visible cursor that travels to what it is about to click, text typed a
  character at a time instead of whole fields appearing at once, and the camera pushing in on
  whatever is being filled in. It now ships as H.264 alongside AV1, so it plays for visitors
  whose browsers cannot decode AV1 rather than showing the fallback text
  ([#333](https://github.com/fclairamb/solidping/issues/333))
  ([97f772c](https://github.com/fclairamb/solidping/commit/97f772c114dc3f66a4d0749128da9c13e5978c65))


### Bug Fixes

* **notifications:** the "New membership request" email sent to an organization's admins now
  links to the page that actually lists pending requests. Its button pointed at the members list
  carrying a `?tab=requests` parameter that nothing has ever read, so an admin who clicked
  through landed on the member list and had to go find the requests themselves. Links already
  sitting in inboxes keep working — the old address redirects to the right page. The same email
  also no longer leaves a blank where the organization's name belongs when that organization has
  none set, which had been producing sentences reading "has asked to join  on SolidPing" and
  "you're an admin of ." ([#333](https://github.com/fclairamb/solidping/issues/333))
  ([97f772c](https://github.com/fclairamb/solidping/commit/97f772c114dc3f66a4d0749128da9c13e5978c65))
* **status-pages:** the embeddable status widget now loads when it is served from a custom
  status-page domain. `GET /embed/v1/widget.js` returned the status page's HTML shell instead of
  the script on any custom domain, so the `<script>` tag a customer had pasted into their own
  site received HTML, failed to parse, and the widget silently never appeared — with nothing
  logged anywhere to say so. That was the one host where it mattered most, since the snippet
  points at whatever hostname the status page is publicly known by
  ([#330](https://github.com/fclairamb/solidping/issues/330))
  ([2b33972](https://github.com/fclairamb/solidping/commit/2b33972912729d2a51345905747f50dec77f337b))
* **worker:** a worker whose name begins with a digit is now accepted, which fixes
  `docker run ghcr.io/fclairamb/solidping` refusing to start roughly three times in four. Docker
  names a container by the 12-character hex of its id, ten of the sixteen possible first
  characters are digits, and the worker-name pattern insisted on a leading letter — so the same
  command worked for one person and failed for the next, presenting as a flaky image rather than
  as a rule about names. Nothing ever required the leading letter
  ([#334](https://github.com/fclairamb/solidping/issues/334))
  ([a092444](https://github.com/fclairamb/solidping/commit/a092444a12297249e5ccc2a9994db206b524b941))
* **deps:** update go dependencies (non-major)
  ([#326](https://github.com/fclairamb/solidping/issues/326))
  ([0022efb](https://github.com/fclairamb/solidping/commit/0022efb7d3506f84a510b0bfa06a53497ab0bb0f))

## [0.23.1](https://github.com/fclairamb/solidping/compare/v0.23.0...v0.23.1) (2026-09-05)


### Bug Fixes

* **slack:** connecting a Slack workspace from **Integrations → New** works again. The install
  looked like it was going to succeed — Slack showed its usual permission screen, you pressed
  Allow — and then the browser landed on a generic "install failed" page that said nothing about
  what had gone wrong. SolidPing was telling Slack which address to send the finished install
  back to, but then leaving that same address out when it traded the resulting code for an
  access token, and Slack refuses the exchange outright when the two do not match. Signing in
  *with* Slack was never affected, which is why a completely broken install path went unnoticed
  for so long: the working sign-in sat next to it and hid it. Both steps now read the address
  from one shared place, so they cannot drift apart again
  ([#327](https://github.com/fclairamb/solidping/issues/327))
  ([7eed9a2](https://github.com/fclairamb/solidping/commit/7eed9a2825f403431a54ab753d095b5f7ee15f87))

## [0.23.0](https://github.com/fclairamb/solidping/compare/v0.22.1...v0.23.0) (2026-09-04)


### Features

* **notifications:** SolidPing can now tell you when something needs a person, without you
  watching for it. A support request being filed, or a new organization signing up, is delivered
  to super-admins over the media you already have configured — email, Slack, Telegram and the
  rest — and a new **Server → Notifications** page controls which events go out and to whom.
  Recipients are resolved at delivery time rather than when the event fires, so an account that
  has lost super-admin stops receiving them immediately, and a medium you have not configured is
  recorded as skipped rather than reported as a failed delivery. Signup notices name the
  organization the new user landed in
  ([#318](https://github.com/fclairamb/solidping/issues/318))
  ([7990c78](https://github.com/fclairamb/solidping/commit/7990c78f810ba750d4e097d6a4470bba6c4c6f0d))
* **checks:** a check's dependencies are now edited on the check edit form, alongside everything
  else about it, instead of being changed in place on the detail page. The detail page keeps a
  read-only summary of what a check depends on, so viewing an incident no longer puts editable
  controls in front of you. Editing also stopped quietly discarding two fields it had been
  dropping: the dependency kind and its description now survive being loaded into the form and
  saved back ([#318](https://github.com/fclairamb/solidping/issues/318))
  ([7990c78](https://github.com/fclairamb/solidping/commit/7990c78f810ba750d4e097d6a4470bba6c4c6f0d))
* **onboarding:** the “Getting started” checklist has been redesigned. It highlights the next
  step you have not done yet rather than leaving you to find it, shows completed work without
  striking it through, and no longer turns its progress bar red on the last step — a full bar
  now reads as finished rather than as an error. All of its motion respects a reduced-motion
  preference ([#318](https://github.com/fclairamb/solidping/issues/318))
  ([7990c78](https://github.com/fclairamb/solidping/commit/7990c78f810ba750d4e097d6a4470bba6c4c6f0d))


### Bug Fixes

* **checks:** stored credentials can be decrypted again after a restart. Each organization's
  encryption key is kept wrapped in a small envelope, but the code reading it back expected the
  bare value, so a freshly started process could not open the key and every credential encrypted
  with it — check and integration secrets — failed to decrypt until something warmed the cache.
  This had been the case since May and was invisible to a long-running server, which is why it
  survived so long. The key is now read back in whichever shape it was stored, is round-tripped
  once to prove it actually opens before it is cached, and a key that fails to load is reloaded
  rather than regenerated — regenerating would have produced a working server that could no
  longer read a single existing secret
  ([#318](https://github.com/fclairamb/solidping/issues/318))
  ([7990c78](https://github.com/fclairamb/solidping/commit/7990c78f810ba750d4e097d6a4470bba6c4c6f0d))
* **database:** an embedded-PostgreSQL deployment (`SP_DATABASE_TYPE=postgres-embedded`) no
  longer fails under concurrency with `sorry, too many clients already`. The embedded server is
  started with ten connections, three of which PostgreSQL reserves for superusers, while the
  pool opened against it was unbounded — so past seven simultaneous queries the extras were
  refused outright instead of waiting their turn. The pool is now bounded below that ceiling,
  which turns refusals into a short queue. This mode is intended for tests and light local use
  and its limits are fixed, as the database configuration page now states
  ([#318](https://github.com/fclairamb/solidping/issues/318))
  ([7990c78](https://github.com/fclairamb/solidping/commit/7990c78f810ba750d4e097d6a4470bba6c4c6f0d))
* **deps:** update github.com/dop251/goja digest to f87b40a
  ([#312](https://github.com/fclairamb/solidping/issues/312))
  ([43bac80](https://github.com/fclairamb/solidping/commit/43bac80990682605704367b6b0708f35d3c532ee))
* **deps:** update module github.com/go-jose/go-jose/v4 to v4.1.5
  ([#313](https://github.com/fclairamb/solidping/issues/313))
  ([48344aa](https://github.com/fclairamb/solidping/commit/48344aaec0d67b9efaeb36092497ecfde1863fcb))
* **deps:** update module golang.org/x/crypto to v0.56.0
  ([#310](https://github.com/fclairamb/solidping/issues/310))
  ([e9de249](https://github.com/fclairamb/solidping/commit/e9de249b45496d1426ccbdd13e682ace04f0aa4e))

## [0.22.1](https://github.com/fclairamb/solidping/compare/v0.22.0...v0.22.1) (2026-09-03)


### Bug Fixes

* **heartbeat:** a heartbeat that stops beating is now detected on schedule instead of after a
  random delay. Every period the scheduler writes its own result row, and it was then reading
  back the newest row of any kind to decide the check's state - which, from the second period
  after a beat, was its own previous row rather than the beat. Detection therefore became a coin
  flip on scheduling jitter: a dead heartbeat stayed up for an unpredictable number of extra
  periods, with no upper bound. When it finally flipped, the row that opened the incident
  reported an overdue time of a few milliseconds and a last-signal timestamp pointing at another
  scheduler row, and those wrong values were what the incident snapshot and every notification
  carried. The "run started but never completed" timeout could not fire at all, because each
  evaluation re-anchored the run on itself. The evaluation now reads the newest inbound signal
  specifically, so overdue detection fires when it should, the diagnostics name the real beat,
  and stale runs time out after two periods as designed. The same fix covers email checks, which
  share the code path ([#309](https://github.com/fclairamb/solidping/issues/309))
  ([b6a80e2](https://github.com/fclairamb/solidping/commit/b6a80e29baca025130911deab4a113434806f7d9))
* **heartbeat:** a scheduler row no longer looks like a beat that was never recorded. Both kinds
  of row read "Heartbeat received" with status up, so opening the row written seconds after a
  ping showed no caller details and a bare JSON dump - and the reasonable conclusion was that
  the ping had not been recorded at all. Scheduler rows now say what they are: the on-time
  message reads "Heartbeat on time" while a real beat keeps "Heartbeat received", the results
  table tags them with a muted "Evaluation" badge, and opening one explains which worker wrote
  it, when the last real signal arrived, how long before this evaluation that was, and links
  straight to that beat. A row whose most recent signal was a *failed* beat now says the last
  heartbeat reported failure, rather than the flatly untrue "no heartbeat received". What is
  stored for an actual beat is unchanged, byte for byte
  ([#309](https://github.com/fclairamb/solidping/issues/309))
  ([b6a80e2](https://github.com/fclairamb/solidping/commit/b6a80e29baca025130911deab4a113434806f7d9))
* **status pages:** a published incident can no longer outlive the outage it describes.
  Publishing an already-resolved incident created a fresh entry in the investigating state, as
  though the outage were live, and publishing also marked the entry as human-authored - which
  meant the default "resolve automatically if untouched" policy behaved exactly like "never".
  One such entry sat open on a public page for ten days: the wallboard showed "Some Systems
  Degraded" while every check was up and the ordinary status page said "All Systems
  Operational", with nothing in the dashboard connecting the two. Publishing a resolved incident
  now produces a resolved entry carrying the incident's own resolution time and a retroactive
  timeline, linking an incident to a page no longer counts as taking over the narrative, and
  auto-resolve now covers any entry linked to the resolving incident whether a person or a
  machine published it. Free-form entries with no linked incident are still never touched
  automatically. Relapse handling was widened to match, so an entry that closes automatically
  also reopens automatically rather than leaving a live outage unannounced
  ([#309](https://github.com/fclairamb/solidping/issues/309))
  ([b6a80e2](https://github.com/fclairamb/solidping/commit/b6a80e29baca025130911deab4a113434806f7d9))
* **status pages:** where this state can still arise, it is now visible. The dashboard warns on
  both the checks list and the status-page view when an incident is open on a public page while
  every check behind it is up, linking straight to the entry, and the wallboard says when its
  amber comes from a published incident rather than from a failing check - without claiming all
  services are passing on a page where they demonstrably are not
  ([#309](https://github.com/fclairamb/solidping/issues/309))
  ([b6a80e2](https://github.com/fclairamb/solidping/commit/b6a80e29baca025130911deab4a113434806f7d9))
* **heartbeat:** the embedded TCP/UDP panel on a heartbeat check is collapsed by default. It was
  fully expanded on every heartbeat check, doubling the height of the endpoint card and pushing
  the response-time chart down the page for the majority of users who only ever use the HTTPS
  URL. It now collapses behind a summary that still names what is enabled, with each `netcat`
  one-liner as its own disclosure. The token-rotation warning deliberately stays outside the
  collapsed section, because it is a security notice. The Arduino/ESP sketch that was rendered
  inline has been replaced by a link to the documentation page that already published it
  alongside the counter recipe and the security discussion, so the two copies can no longer
  drift apart ([#309](https://github.com/fclairamb/solidping/issues/309))
  ([b6a80e2](https://github.com/fclairamb/solidping/commit/b6a80e29baca025130911deab4a113434806f7d9))
* **reports:** the "create a weekly uptime report for me" shortcut produces a report with checks
  in it. It previously created a schedule with an empty scope - which the server correctly
  treats as covering the whole organization, but which presents as two empty pickers and nothing
  the reader can point at. It now attaches the ten most recently created checks, falling back to
  the organization-wide scope only when there are no checks to attach
  ([#309](https://github.com/fclairamb/solidping/issues/309))
  ([b6a80e2](https://github.com/fclairamb/solidping/commit/b6a80e29baca025130911deab4a113434806f7d9))
* **deps:** update dependency @simplewebauthn/browser to v14
  ([#308](https://github.com/fclairamb/solidping/issues/308))
  ([3b11351](https://github.com/fclairamb/solidping/commit/3b113519042cfdb789073560ef211a1ed218fb07))
* **deps:** update dependency docusaurus-plugin-llms to ^0.6.0
  ([#303](https://github.com/fclairamb/solidping/issues/303))
  ([8be59d5](https://github.com/fclairamb/solidping/commit/8be59d56154be2f295ef186b5f5753d79ed7bd06))
* **deps:** update go dependencies (non-major)
  ([#306](https://github.com/fclairamb/solidping/issues/306))
  ([91084ca](https://github.com/fclairamb/solidping/commit/91084cacd94cec7e18f5a70aa551ba53cb1fd9ac))

## [0.22.0](https://github.com/fclairamb/solidping/compare/v0.21.2...v0.22.0) (2026-09-02)


### Features

* **heartbeat:** embedded devices can send beats without a TLS stack. Heartbeat checks accepted
  beats over HTTPS only, which ruled out the hardware the primitive suits best -
  microcontrollers, cellular modems driven by AT commands, battery sensors, legacy PLCs -
  because TLS costs tens of KB of RAM, a certificate store and a correct clock, and HTTP framing
  is pure overhead for a message meaning "I'm alive". Two optional listeners, off by default and
  sharing port 4001 on both TCP and UDP, now accept a one-line beat that is still debuggable
  with `netcat`: `SP1` carries the token in plaintext, and `SP2` is signed with HMAC-SHA256
  keyed by the token, so no secret travels on the wire and a beat stays around 80 bytes. Replay
  protection is a strictly-increasing per-check counter enforced by the database itself, so an
  old datagram is refused and even the newest one cannot be replayed. The per-check
  `require_hmac` option rejects `SP1` outright, and the dashboard pairs that toggle with a
  prompt to rotate the token, because a check that ever accepted `SP1` has already exposed the
  key that signs `SP2`. Failed beats get no reply at all, so the listeners cannot be used to
  probe which organizations, checks or tokens exist, and a reply is never larger than the
  datagram that prompted it. Enabling the ports is a deployment decision; the new "Embedded /
  push monitoring" documentation page covers both message forms, the device-side counter recipe
  and the security trade-offs of each
  ([#301](https://github.com/fclairamb/solidping/issues/301))
  ([ecde564](https://github.com/fclairamb/solidping/commit/ecde56400e4f7c85e62025ac0df1e701a1854bcd))
* **heartbeat:** a beat can carry readings, not just aliveness. Both message forms accept an
  optional annotation - a status word plus `key=value` pairs - and numeric values are stored as
  check metrics, so battery voltage, signal strength or temperature arrive in a single UDP
  datagram and become charts on the check page. A malformed annotation never invalidates the
  beat: parsing is best-effort and falls back to storing the raw text, because a firmware typo
  in a key name must not make a healthy device look dead. The HTTPS ingest accepts the same
  annotation, so the field means one thing across all three transports
  ([#301](https://github.com/fclairamb/solidping/issues/301))
  ([ecde564](https://github.com/fclairamb/solidping/commit/ecde56400e4f7c85e62025ac0df1e701a1854bcd))
* **grpc:** gRPC checks report where the time actually went. `connection_time_ms` was measuring
  almost nothing - the client connects lazily, so that number covered little more than object
  construction while the real DNS, TCP and TLS cost hid inside the RPC timing. The connection is
  now established up front and instrumented, so a check reports genuine DNS, connect,
  TLS-handshake and RPC durations, and a failure is attributed to the phase that failed instead
  of collapsing into one opaque RPC error. Checking a service the server never registered - the
  most common misconfiguration - now says so in plain words rather than surfacing a raw
  `NotFound`. A `NOT_SERVING` response still keeps its measured latency, so a service can be
  watched slowing down before it drains
  ([#301](https://github.com/fclairamb/solidping/issues/301))
  ([ecde564](https://github.com/fclairamb/solidping/commit/ecde56400e4f7c85e62025ac0df1e701a1854bcd))
* **grpc:** gRPC checks can authenticate. Checks now send request metadata, including secret
  metadata that is encrypted at rest and never echoed back, so a health endpoint behind an
  authenticating proxy can be monitored at all. The dashboard form was previously a stub
  exposing only host, port, service name and TLS; it now also offers TLS verification skipping,
  the timeout, and editors for both plain and secret metadata
  ([#301](https://github.com/fclairamb/solidping/issues/301))
  ([ecde564](https://github.com/fclairamb/solidping/commit/ecde56400e4f7c85e62025ac0df1e701a1854bcd))
* **reports:** uptime report emails compare periods, rank by severity, and summarise response
  times. The scheduled report showed a single period in isolation. It now carries
  period-over-period trends, a response-time summary with minimum, maximum and slow-sample
  counts, the average incident duration, and a check table ordered worst-first with a per-day
  availability strip - so a failing check can no longer sit unnoticed at the bottom of an
  alphabetical list, and the table's 50-row cap now keeps the worst rows and says how many were
  left out. The degenerate cases got as much care as the happy path, because that is where a
  recurring digest starts misleading people: zero is never coloured as an improvement, a period
  with no baseline omits the comparison instead of printing a meaningless "+/-0.00%", a monitor
  that was down for the whole period gets a plain factual sentence rather than a grid of zeros
  and a falsely cheerful response-time trend measured on error responses, and days before a
  check existed are grey rather than red
  ([#301](https://github.com/fclairamb/solidping/issues/301))
  ([ecde564](https://github.com/fclairamb/solidping/commit/ecde56400e4f7c85e62025ac0df1e701a1854bcd))
* **dashboard:** the "Getting started" checklist rows have their own background and a distinct
  completed state, instead of the card's tint showing through every row and leaving finished
  steps looking much like outstanding ones
  ([#301](https://github.com/fclairamb/solidping/issues/301))
  ([ecde564](https://github.com/fclairamb/solidping/commit/ecde56400e4f7c85e62025ac0df1e701a1854bcd))


### Bug Fixes

* **checks:** editing a heartbeat check no longer destroys its ping token. Configuration updates
  replace the stored object wholesale on the public API, and the regenerated token was being
  discarded because validation ran against a copy - so a `PATCH` that set any single heartbeat
  option silently invalidated the URL the device was posting to, and the check went quiet for
  reasons nothing explained. The token is now preserved across a partial update, while an
  explicitly supplied one still wins ([#301](https://github.com/fclairamb/solidping/issues/301))
  ([ecde564](https://github.com/fclairamb/solidping/commit/ecde56400e4f7c85e62025ac0df1e701a1854bcd))
* **reports:** an uptime report with no incidents in either period prints "0" rather than "<no
  value>". The previous period's incident count was omitted from the rendered data whenever it
  was zero, which is the commonest healthy report there is, and the template had nothing to
  substitute ([#301](https://github.com/fclairamb/solidping/issues/301))
  ([ecde564](https://github.com/fclairamb/solidping/commit/ecde56400e4f7c85e62025ac0df1e701a1854bcd))
* **deps:** update github.com/dop251/goja digest to 43234fa
  ([#300](https://github.com/fclairamb/solidping/issues/300))
  ([9c9b3e2](https://github.com/fclairamb/solidping/commit/9c9b3e28124afcc3a0425dd596598015a5f8ba05))
* **deps:** update module github.com/aws/aws-sdk-go-v2/service/s3 to v1.110.0
  ([#298](https://github.com/fclairamb/solidping/issues/298))
  ([2482111](https://github.com/fclairamb/solidping/commit/24821117589350c2ee3af7fe85709346775b76e0))

## [0.21.2](https://github.com/fclairamb/solidping/compare/v0.21.1...v0.21.2) (2026-09-01)


### Bug Fixes

* **storage:** uploaded files survive a container restart. `SP_FILESTORAGE_LOCAL_ROOT` was never
  actually read — the configuration loader mapped the name to a key that did not match the one
  the setting is declared under, so an operator who pointed it at a mounted volume kept writing
  to the default path inside the image and lost every organization logo, status-page asset and
  incident screenshot on the next deploy. Nothing failed at upload time, which is why it went
  unnoticed until a later read returned `file not found in storage`. The variable is now
  honoured, and the Docker, Docker Compose and Kubernetes installation guides mount a volume for
  it — none of them did, while all of them mounted one for the database. File storage also has a
  documentation page of its own for the first time, covering both backends, how credentials are
  resolved, and worked examples for MinIO, OVHcloud and AWS
  ([#296](https://github.com/fclairamb/solidping/issues/296))
  ([0318192](https://github.com/fclairamb/solidping/commit/03181925d84b9b4d698b6a66929cae76682046c6))
* **incidents:** a cascading outage pages once for the cause instead of once per dependent.
  Rollup could only suppress the pages it had not yet sent, and a parent check is inherently
  later to notice an outage than the services depending on it — by up to one probe interval plus
  its connection timeout, even when parent and children are configured identically. The children
  therefore finished their confirmation window first and paged before there was a parent
  incident to attribute them to; a real broker outage produced five reports instead of one this
  way. A check whose confirmation has elapsed now waits while a hard parent is itself still
  validating, so the parent opens first and the existing rollup suppresses the children before
  anything is sent. The hold costs nothing when the parent is healthy — a check failing on its
  own still confirms at exactly its configured period — and each parent can only hold a child
  for one bounded window, so a parent stuck validating cannot delay a page indefinitely. The
  dependencies view now also warns, without blocking anything, when a check's confirmation is
  too short for its parent to have plausibly noticed the same outage
  ([#296](https://github.com/fclairamb/solidping/issues/296))
  ([0318192](https://github.com/fclairamb/solidping/commit/03181925d84b9b4d698b6a66929cae76682046c6))
* **incidents:** resolving a rollup parent no longer erases the record of the cascade. Detaching
  a child that had already recovered cleared both its suppression flag and the attribution
  naming the incident that caused it, so once the parent resolved, ten of eleven dependent
  incidents from a real outage read as though rollup had never run, and the investigation had to
  be rebuilt from the events feed. The attribution is now kept as the historical record and only
  the suppression is cleared, and the detach finally emits the `incident.rollup_detached`
  timeline event the documentation had described for some time but which had never existed. A
  detached child that fails again before its own incident closes still pages, exactly as before
  ([#296](https://github.com/fclairamb/solidping/issues/296))
  ([0318192](https://github.com/fclairamb/solidping/commit/03181925d84b9b4d698b6a66929cae76682046c6))
* **incidents:** the confirmation hold measures the same window no matter which path reported
  the result. The per-check timeout it depends on was converted from configuration separately at
  each call site, and the heartbeat, inbound-mail and MCP ingest paths never did the conversion,
  so they silently used the built-in 15 second default. At shipped settings the two values agree
  and nothing is visible; an operator who raised or lowered the ceiling got a hold whose length
  depended on which path happened to see the failure. There is now a single conversion every
  consumer goes through ([#296](https://github.com/fclairamb/solidping/issues/296))
  ([0318192](https://github.com/fclairamb/solidping/commit/03181925d84b9b4d698b6a66929cae76682046c6))
* **dashboard:** the “create your first check” screen goes away as soon as a check exists.
  Whether the dashboard shows onboarding or its normal view is decided by a statistics endpoint,
  and three caches stacked up in front of it: a one-minute server-side snapshot with no
  invalidation, no client-side refresh when a check is created or deleted, and a poll stretched
  to five minutes whenever the live connection is up. Together they could leave the onboarding
  screen sitting over an organization that already had checks for several minutes, and reloading
  the page did not help, because the server-side snapshot outlived the reload. Creating or
  deleting a check now clears that snapshot immediately and refreshes the dashboard, including
  when the check is created over the API or through MCP rather than in the browser
  ([#296](https://github.com/fclairamb/solidping/issues/296))
  ([0318192](https://github.com/fclairamb/solidping/commit/03181925d84b9b4d698b6a66929cae76682046c6))
* **deps:** update go dependencies (non-major)
  ([#293](https://github.com/fclairamb/solidping/issues/293))
  ([5e962ac](https://github.com/fclairamb/solidping/commit/5e962ac103e067b0bd2c3e633896dc5d5249a17a)),
  ([#297](https://github.com/fclairamb/solidping/issues/297))
  ([2c2fbdb](https://github.com/fclairamb/solidping/commit/2c2fbdbba0b840031c132d4fcf9bcc1bf45c7e11))
* **deps:** update module github.com/prometheus/client_model to v0.6.3
  ([#295](https://github.com/fclairamb/solidping/issues/295))
  ([d2d936b](https://github.com/fclairamb/solidping/commit/d2d936bb80810e90365d841bbedea97e91a031c3))

## [0.21.1](https://github.com/fclairamb/solidping/compare/v0.21.0...v0.21.1) (2026-08-31)


### Bug Fixes

* **docs:** the documentation sidebar names the API reference "API Reference" again, instead of
  listing it as the raw folder name `api`. The sidebar is generated from the folder layout, so a
  section's display name has to come from a `_category_.json` file inside it — that file was
  already accounted for in the repository's ignore rules, with a comment saying the label is
  kept, but it had never actually been committed, so the site fell back to the directory name
  ([#291](https://github.com/fclairamb/solidping/issues/291))
  ([830d108](https://github.com/fclairamb/solidping/commit/830d108a2fd345cbb36a8706fd93296665204d60))
* **docs:** `/docs/changelog` lists the real release history again instead of reading "No
  changelog available yet.". The page is generated at build time from this file, but the
  container build never copied `CHANGELOG.md` into the stage that builds the documentation, so
  the generator hit its fallback and every published image shipped an empty changelog page.
  Local documentation builds were unaffected — the file is simply there on a developer's machine
  — which is why it went unnoticed ([#291](https://github.com/fclairamb/solidping/issues/291))
  ([830d108](https://github.com/fclairamb/solidping/commit/830d108a2fd345cbb36a8706fd93296665204d60))

## [0.21.0](https://github.com/fclairamb/solidping/compare/v0.20.0...v0.21.0) (2026-08-31)


### Features

* **status pages:** TV mode — a wallboard rendering of any status page, at `/{org}/{page}/tv`,
  `/{org}/tv` for the default page, and `/tv` on a custom domain. One non-scrolling viewport
  built to be read from across a room rather than at arm's length: the ambient state is carried
  by an icon and the state spelled out in words as well as colour, active incidents are cycled
  rather than shrunk to fit, and the board shows how long it has been since the last incident.
  If it stops hearing from the API it drops to grey instead of leaving a frozen green screen up
  during an outage. Pages can now also publish a page-level uptime figure, and a revocable kiosk
  token lets a wall panel render a non-public page unattended for months without a login
  ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))
* **status pages:** a section can now carry a membership rule instead of being hand-curated —
  every check, or every check matching a set of labels. A reconciler materializes the matching
  components and keeps them in step as checks come and go, so a page no longer drifts out of
  date every time someone adds a check. Sections dedupe page-wide, and a section whose matches
  were all claimed by an earlier one now says so, with the remedy, instead of rendering empty
  and looking like a broken label filter
  ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))
* **status pages:** the badge and widget previews on the appearance page open the status page
  when clicked, and the copyable badge snippets are now links themselves — a badge pasted into a
  README or a footer points back at the status page instead of being an inert image
  ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))
* **status pages:** affected services on the wallboard name the failing checks and how long each
  has been failing, and the recently-resolved strip says when an incident happened rather than
  only how long it lasted. Previously a board could go fully red while its only text read "N
  days since the last incident", because the colour comes from live check data but the
  explanation waited on incident publication
  ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))
* **onboarding:** one-click defaults. A magic wand on the integrations, report-schedule,
  status-page and status-pages-list screens creates the sensible default outright — the
  status-pages wand builds a page named after the organization with every check attached — and
  only appears while the matching Getting Started step is still outstanding. The checklist card
  is tinted, its rows are clickable, and its status-page step now lands on the list where the
  wand is, rather than on a blank form
  ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))
* **slack:** the `/solidping` slash command works. It was registered in the app manifests and
  documented publicly but had no handler, so every documented subcommand — `/solidping help`
  included — answered `Unknown command`. `check`, `comment`, `list`, `create`, `config`,
  `incidents` and `help` all now route through the same parser as an @-mention and answer
  privately in-channel, and `check` acknowledges immediately and reports back over Slack's
  response URL rather than risking the three-second timeout
  ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))
* **email:** notification emails ship a designed dark palette, and the dashboard's email preview
  gained a light/dark toggle so you can see both before sending
  ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))
* **whatsapp:** support messages are marked read when an operator reads or replies to them, so
  the person who wrote in sees their message was picked up
  ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))
* **dashboard:** organizations can be switched from the command palette, and its ambiguous
  "Settings" entry is now "Organization Settings". Creating a check from the quick-start lands
  on that check's own page rather than a generic dashboard
  ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))
* **docs:** the changelog is published at `/docs/changelog`, generated from this file at build
  time with reference clutter stripped and dependency bumps filtered out
  ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))


### Bug Fixes

* **api:** cross-origin requests are governed by a real allowlist. Every response paired
  `Access-Control-Allow-Origin: *` with `Access-Control-Allow-Credentials: true` — a combination
  the Fetch standard forbids, so the credentials flag never took effect and any cross-origin
  caller sending cookies or an `Authorization` header was refused by the browser. Allowed
  origins are now configurable (`SP_CORS_ALLOWED_ORIGINS`, defaulting to the instance's own
  public URL) and echoed back individually with `Vary: Origin`; genuinely public,
  credential-free surfaces — public status pages, the embeddable widget and the analytics ingest
  path — keep a wildcard without credentials, since the sites embedding them can never be listed
  in advance. Nothing was broken by this in practice, because the dashboard is same-origin, but
  it blocked any second origin from using the API
  ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))
* **api:** the analytics ingest proxy no longer emits duplicate CORS headers, and answers
  preflight. It forwarded the upstream's `Access-Control-*` headers on top of its own, so
  browsers saw each header twice and rejected the response outright — invisible to `curl` and
  every other non-browser probe — and it had no `OPTIONS` route at all, so any preflighted
  request failed before it was sent ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))
* **checks:** a check whose type is changed now reaches the workers. The comparison deciding
  whether a check's configuration had changed was blind to the type field, so a type-only edit
  was saved but never propagated, and the worker went on running the old configuration
  indefinitely ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))
* **checks:** `PATCH /checks` validates the merged configuration. Partial updates skipped the
  type-specific validation the create path runs, so an update could store a configuration that
  could never have been created ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))
* **api:** an explicit `0`, `false` or empty string on create now reaches the database. The
  ORM's default-value annotations caused zero values to be omitted from the insert entirely, so
  a field explicitly set to its zero value silently took the schema default instead —
  repository-wide, on every affected column
  ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))
* **entitlements:** a plan change takes effect immediately. The cached per-organization
  rate-limit bucket kept its old capacity after entitlements changed, so an upgrade did not
  raise the limit until the bucket expired on its own
  ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))
* **auth:** confirming a registration no longer logs you straight back out. For a new email
  matching no existing organization the confirmation carried no session, so the dashboard stored
  the string `"undefined"` as a token, failed its next call and bounced to the login screen
  reporting an expired session — while the account had in fact been created, so trying again
  reported the address as taken. The dashboard also no longer 401-bounces off its own
  `/register` page ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))
* **dashboard:** an invitation link that fails for a transient reason no longer claims to be
  expired. Any error at all — a rate limit, a server error, a dropped connection — rendered the
  same "this invitation link is invalid or has expired" card, which is a dead end for someone
  holding a perfectly good invitation. Only a genuinely unknown token shows it now; everything
  else offers a retry ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))
* **notifications:** acknowledgement, comment, resolution and reopen replies in Slack link to
  the incident first rather than to the check, since the incident is where the context lives
  ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))
* **dashboard:** comments on an incident render their formatting instead of appearing as plain
  text, the organization section opens on Members to match its own tab order, and the check
  detail page's documentation icon sits at the top right like every other page
  ([#288](https://github.com/fclairamb/solidping/issues/288))
  ([b0e3192](https://github.com/fclairamb/solidping/commit/b0e31922e80f5c90cb95598037d9a576860f1b17))
* **deps:** update module filippo.io/age to v1.3.2
  ([#286](https://github.com/fclairamb/solidping/issues/286))
  ([316a448](https://github.com/fclairamb/solidping/commit/316a44876c6032d15ec6ebd87bb502c70ade0a7e))

## [0.20.0](https://github.com/fclairamb/solidping/compare/v0.19.1...v0.20.0) (2026-08-29)


### Features

* **onboarding:** a getting-started checklist on the org dashboard, appearing once the first
  check exists. Every step is derived from real resources rather than a stored per-step flag, so
  it cannot drift out of sync with what the org has actually configured, and it self-dismisses
  with an "all set" state instead of squatting on a fully configured dashboard. It replaces the
  one-shot first-result banner, whose dismissal lived in `localStorage` and so was lost on
  another device: dismissal now persists server-side per user per org, and can be re-enabled
  from the account page ([#282](https://github.com/fclairamb/solidping/issues/282))
  ([289478e](https://github.com/fclairamb/solidping/commit/289478e7ee97a156a7747591bb6b94cdbac9a4c6))
* **alerting:** a newly created org is no longer silent by default. It is seeded with an enabled
  default email integration addressed to its owner — which the existing default-integration
  auto-attach then wires onto every check the org creates — and an org-wide weekly uptime
  report. Seeding is best-effort and never fails signup; existing orgs are untouched, and the
  bootstrap and test orgs are deliberately excluded
  ([#282](https://github.com/fclairamb/solidping/issues/282))
  ([289478e](https://github.com/fclairamb/solidping/commit/289478e7ee97a156a7747591bb6b94cdbac9a4c6))
* **status pages:** publishing a check now takes one step instead of three. The check detail
  page offers "Publish on a status page", which opens the create form prefilled with that check;
  creation accepts an initial set of checks and always lays down a default "Services" section,
  so a new page is no longer born empty. Page, section and resources are written in a single
  transaction, so a rejected request leaves nothing behind
  ([#282](https://github.com/fclairamb/solidping/issues/282))
  ([289478e](https://github.com/fclairamb/solidping/commit/289478e7ee97a156a7747591bb6b94cdbac9a4c6))
* **checks:** JSONPath assertions are editable in the dashboard. The editor existed but had
  never been wired into the HTTP form, so assertions could only be managed through the API —
  and, worse, saving the check from the form silently discarded them. Failed assertions now also
  surface on the check detail page ([#282](https://github.com/fclairamb/solidping/issues/282))
  ([289478e](https://github.com/fclairamb/solidping/commit/289478e7ee97a156a7747591bb6b94cdbac9a4c6))
* **incidents:** unacknowledgement is announced to the same reach as the original alert, and
  escalation resumes from the rung it was paused at rather than restarting or silently stopping
  ([#282](https://github.com/fclairamb/solidping/issues/282))
  ([289478e](https://github.com/fclairamb/solidping/commit/289478e7ee97a156a7747591bb6b94cdbac9a4c6))
* **sftp:** keyboard-interactive authentication, so servers that decline plain password auth can
  still be checked ([#282](https://github.com/fclairamb/solidping/issues/282))
  ([289478e](https://github.com/fclairamb/solidping/commit/289478e7ee97a156a7747591bb6b94cdbac9a4c6))
* **reports:** uptime report emails link straight to the check and SLO they describe
  ([#282](https://github.com/fclairamb/solidping/issues/282))
  ([289478e](https://github.com/fclairamb/solidping/commit/289478e7ee97a156a7747591bb6b94cdbac9a4c6))
* **api:** per-user UI state endpoints (`/api/v1/me/ui-state/:key`), scoped to the authenticated
  user with an allowlisted key shape and a size cap, so a per-user preference no longer has to
  live in browser storage ([#282](https://github.com/fclairamb/solidping/issues/282))
  ([289478e](https://github.com/fclairamb/solidping/commit/289478e7ee97a156a7747591bb6b94cdbac9a4c6))


### Bug Fixes

* **auth:** registering or accepting an invite with a too-short password answers
  `400 VALIDATION_ERROR` instead of `500 INTERNAL_ERROR`. A user typo was being reported as a
  server fault, paging Sentry each time. A sweep of the sibling error helpers found three
  further unmapped sentinels falling through to the same generic 500
  ([#282](https://github.com/fclairamb/solidping/issues/282))
  ([289478e](https://github.com/fclairamb/solidping/commit/289478e7ee97a156a7747591bb6b94cdbac9a4c6))
* **checks:** `/checks/validate` no longer answers `valid: true` for a payload that
  `POST /checks` then rejects. The two endpoints decoded into unrelated structs, so validate
  never even saw fields the create path refuses — including `internal`, the one field guarding
  the quota exemption. Request-level validation is now a single shared routine both paths run,
  with create's status codes, field names and messages unchanged
  ([#282](https://github.com/fclairamb/solidping/issues/282))
  ([289478e](https://github.com/fclairamb/solidping/commit/289478e7ee97a156a7747591bb6b94cdbac9a4c6))
* **dash0:** uploading an organization logo no longer blocks the settings form. The upload
  returns a relative storage path, which landed in a `type="url"` input and tripped native
  validation — so after uploading a logo the owner could not save a name or slug change at all.
  Uploaded file and external URL are now distinct, explicitly labelled sources
  ([#282](https://github.com/fclairamb/solidping/issues/282))
  ([289478e](https://github.com/fclairamb/solidping/commit/289478e7ee97a156a7747591bb6b94cdbac9a4c6))
* **dash0:** an in-flight organization name or slug edit is no longer reverted by the profile
  refresh that follows a save, which had been silently discarding whatever the user typed in the
  interval ([#282](https://github.com/fclairamb/solidping/issues/282))
  ([289478e](https://github.com/fclairamb/solidping/commit/289478e7ee97a156a7747591bb6b94cdbac9a4c6))
* **dash0:** the command palette finds an entity created moments ago. Its entity search shared a
  cache key with other screens under the app's default staleness window, so a status page, SLO
  or escalation policy created in the last minute could stay invisible to search even though it
  already existed ([#282](https://github.com/fclairamb/solidping/issues/282))
  ([289478e](https://github.com/fclairamb/solidping/commit/289478e7ee97a156a7747591bb6b94cdbac9a4c6))
* **dash0:** the maintenance-window edit form waits for its check associations before mounting.
  A window's fields and its checks load as two independent queries, and the form seeded its
  selection once at mount — so if the checks were still in flight the form opened empty and
  saving dropped the window's attached checks
  ([#282](https://github.com/fclairamb/solidping/issues/282))
  ([289478e](https://github.com/fclairamb/solidping/commit/289478e7ee97a156a7747591bb6b94cdbac9a4c6))
* **dash0:** the checks, incidents, members, SLOs and integrations tables are usable on a phone,
  dropping columns by breakpoint and scrolling inside their own container instead of giving the
  page a horizontal scrollbar ([#282](https://github.com/fclairamb/solidping/issues/282))
  ([289478e](https://github.com/fclairamb/solidping/commit/289478e7ee97a156a7747591bb6b94cdbac9a4c6))
* **dash0:** the incidents list shows the check's name rather than its slug, and the dashboard's
  issues banner links through to what it is reporting
  ([#282](https://github.com/fclairamb/solidping/issues/282))
  ([289478e](https://github.com/fclairamb/solidping/commit/289478e7ee97a156a7747591bb6b94cdbac9a4c6))
* **dash0:** the response-time chart marks a failing sample distinctly instead of rendering it
  as an ordinary point, and the check multi-picker shows names instead of raw UUID chips
  ([#282](https://github.com/fclairamb/solidping/issues/282))
  ([289478e](https://github.com/fclairamb/solidping/commit/289478e7ee97a156a7747591bb6b94cdbac9a4c6))
* **agents:** a re-enrolling system agent supersedes the row it replaces, so a redeployed worker
  no longer leaves a stale duplicate behind
  ([#282](https://github.com/fclairamb/solidping/issues/282))
  ([289478e](https://github.com/fclairamb/solidping/commit/289478e7ee97a156a7747591bb6b94cdbac9a4c6))
* **deps:** update go dependencies (non-major)
  ([#279](https://github.com/fclairamb/solidping/issues/279))
  ([4cbcc29](https://github.com/fclairamb/solidping/commit/4cbcc29206ee201276f15f01b695b43c19bbf381),
  [#283](https://github.com/fclairamb/solidping/issues/283))
  ([9709152](https://github.com/fclairamb/solidping/commit/970915284d9af2b905439e45f8ec5aa8818b03d1))

## [0.19.1](https://github.com/fclairamb/solidping/compare/v0.19.0...v0.19.1) (2026-08-28)


### Bug Fixes

* **config:** bind SP_ENCRYPTION_MASTER_KEY so credentials stop being stored in plaintext
  ([#276](https://github.com/fclairamb/solidping/issues/276))
  ([15615ad](https://github.com/fclairamb/solidping/commit/15615ad9e2744988a112e51c8a8f0ffabb72f557))
* **deps:** update github.com/dop251/goja digest to 8f1c069
  ([#275](https://github.com/fclairamb/solidping/issues/275))
  ([550ed79](https://github.com/fclairamb/solidping/commit/550ed79fcf39f5f577d5c41dbddf73191b1c2b4b))
* **email:** link the check page in incident emails instead of the down host
  ([#274](https://github.com/fclairamb/solidping/issues/274))
  ([0daaf40](https://github.com/fclairamb/solidping/commit/0daaf40dd851b9534d98e6fe0cb37f050ed884b2))
* name the license file LICENSE so pkg.go.dev detects it
  ([#272](https://github.com/fclairamb/solidping/issues/272))
  ([f11d7b6](https://github.com/fclairamb/solidping/commit/f11d7b6d252ca049dded188bbffb1bce1a165c01))

## [0.19.0](https://github.com/fclairamb/solidping/compare/v0.18.3...v0.19.0) (2026-08-27)


### Features

* **scheduling:** a check scheduling page that brings an org back under its per-minute rate cap.
  It shows where execution demand actually comes from, lets each check be stretched or disabled
  inline with the header total recalculating before anything is saved, and offers an
  auto-rebalance that proposes longer periods until the org fits its plan. Passive check types
  are excluded from the table and the omission is explained rather than left as a silent gap.
  The table is fully usable on a phone, scrolling inside its own container instead of the page.
  Reached from the checks list and from the over-limit banner
  ([#269](https://github.com/fclairamb/solidping/issues/269))
  ([e662950](https://github.com/fclairamb/solidping/commit/e662950a77a9170e6df4fff9eeeb95e76ac97f21))
* **rate limits:** an over-limit org is now told that its check executions are being skipped,
  rather than left to discover unexplained gaps in its own data. A daily rate-limited-skip
  counter records the loss, `effective_scheduled_at` is preserved across a rate-limited deferral
  so a skipped run is distinguishable from a late one, and internal checks are exempt from both
  per-org rate gates. `checksPerMinute` demand, limit and daily skips are exposed on the
  entitlements payload and surfaced on the Usage page
  ([#269](https://github.com/fclairamb/solidping/issues/269))
  ([e662950](https://github.com/fclairamb/solidping/commit/e662950a77a9170e6df4fff9eeeb95e76ac97f21))
* **availability:** a real 24h availability figure, computed server-side, replacing a fabricated
  100%. A bucketed check-availability endpoint sits behind the shared engine with region-scoped
  reads and one shared bucket classifier, so the dashboard, the uptime bar and the status page
  cannot drift apart on what "available" means. dash0 renders the true KPI and an availability
  strip aligned to the response-time chart; status0 colors its chart strip by availability
  rather than by incidents alone ([#269](https://github.com/fclairamb/solidping/issues/269))
  ([e662950](https://github.com/fclairamb/solidping/commit/e662950a77a9170e6df4fff9eeeb95e76ac97f21))
* **entitlements:** a superadmin org-limits editor, with explicit unlimited toggles rather than
  an empty field standing in for "no cap", plus the endpoints behind it. An admin override now
  outranks the next billing push, so a deliberate manual change is not silently reverted by the
  billing service on its next write ([#269](https://github.com/fclairamb/solidping/issues/269))
  ([e662950](https://github.com/fclairamb/solidping/commit/e662950a77a9170e6df4fff9eeeb95e76ac97f21))
* **integrations:** Gotify and Zulip notification senders, wired into the integration registry
  with their dash0 forms, icons and locale entries
  ([#269](https://github.com/fclairamb/solidping/issues/269))
  ([e662950](https://github.com/fclairamb/solidping/commit/e662950a77a9170e6df4fff9eeeb95e76ac97f21))
* **validation:** check validation now reports *every* finding rather than stopping at the
  first, each carrying a severity, a machine-readable code and the offending slug, alongside an
  org-rate projection and rate-cap warnings. The document-level `internal` flag is flagged in
  validate and its contract documented
  ([#269](https://github.com/fclairamb/solidping/issues/269))
  ([e662950](https://github.com/fclairamb/solidping/commit/e662950a77a9170e6df4fff9eeeb95e76ac97f21))
* **support:** the reply pre-flight is per-thread and refuses unroutable replies outright
  instead of accepting a message that could never be delivered, surfacing the per-thread reason
  and offering a resend ([#269](https://github.com/fclairamb/solidping/issues/269))
  ([e662950](https://github.com/fclairamb/solidping/commit/e662950a77a9170e6df4fff9eeeb95e76ac97f21))
* **openapi:** the spec covers the above — `CheckStats.availability24h`, the superadmin
  entitlements editor and suppression fields, and validate's severities, codes and extended
  request. `internal` is no longer advertised as a writable check field
  ([#269](https://github.com/fclairamb/solidping/issues/269))
  ([e662950](https://github.com/fclairamb/solidping/commit/e662950a77a9170e6df4fff9eeeb95e76ac97f21))


### Bug Fixes

* **slack:** make the install scope request match the app manifests
  ([#267](https://github.com/fclairamb/solidping/issues/267))
  ([a260aca](https://github.com/fclairamb/solidping/commit/a260aca5eff183ee2dfb1d55c05a68a5931e93e2))
* **entitlements:** an admin row's null cap means unlimited, and org admins can no longer
  outrank billing. Legacy admin entitlement rows are relabelled to org-admin before they
  resolve, so a historical row cannot silently read as unlimited, and an org-admin row is
  surfaced as its own provenance rather than as free defaults
  ([#269](https://github.com/fclairamb/solidping/issues/269))
  ([e662950](https://github.com/fclairamb/solidping/commit/e662950a77a9170e6df4fff9eeeb95e76ac97f21))
* **checks:** `internal` is refused on every check write path and no longer typed as writable in
  dash0, closing a route by which a client could mark its own check internal and escape the org
  rate gates ([#269](https://github.com/fclairamb/solidping/issues/269))
  ([e662950](https://github.com/fclairamb/solidping/commit/e662950a77a9170e6df4fff9eeeb95e76ac97f21))
* **dash0:** a 403 renders Permission Denied instead of a generic load error, so a permissions
  problem stops reading as an outage ([#269](https://github.com/fclairamb/solidping/issues/269))
  ([e662950](https://github.com/fclairamb/solidping/commit/e662950a77a9170e6df4fff9eeeb95e76ac97f21))
* **dash0:** the scheduling meter is anchored on the server's own demand figure, its period
  select floors at the server's 10s minimum, and an unparseable stored period falls back to the
  ladder rather than rendering blank. A check's real custom period is shown, with a warning
  before a change would break the org's rate cap
  ([#269](https://github.com/fclairamb/solidping/issues/269))
  ([e662950](https://github.com/fclairamb/solidping/commit/e662950a77a9170e6df4fff9eeeb95e76ac97f21))
* **dash0:** the design reference no longer overflows the page on mobile. Every example row put
  its preview in a bare grid item, which defaults to `min-width: auto`, so a preview wider than
  its column widened the track instead of wrapping — giving the whole page a horizontal
  scrollbar at 375px ([#269](https://github.com/fclairamb/solidping/issues/269))
  ([e662950](https://github.com/fclairamb/solidping/commit/e662950a77a9170e6df4fff9eeeb95e76ac97f21))
* **dash0:** the checks breadcrumb names the scheduling page. It matched the checks section but
  had no leaf, so it rendered a bare non-clickable "Checks" crumb indistinguishable from the
  list page, with no way back ([#269](https://github.com/fclairamb/solidping/issues/269))
  ([e662950](https://github.com/fclairamb/solidping/commit/e662950a77a9170e6df4fff9eeeb95e76ac97f21))
* **integrations:** stale provider links on the Slack and Discord installs are healed rather
  than left pointing at a workspace that no longer resolves
  ([#269](https://github.com/fclairamb/solidping/issues/269))
  ([e662950](https://github.com/fclairamb/solidping/commit/e662950a77a9170e6df4fff9eeeb95e76ac97f21))
* **docs:** the API reference resolves its base URL from the browsing host, and a deliberate
  pick is kept across reference pages instead of being reset on navigation
  ([#269](https://github.com/fclairamb/solidping/issues/269))
  ([e662950](https://github.com/fclairamb/solidping/commit/e662950a77a9170e6df4fff9eeeb95e76ac97f21))
* **zulip:** the incident-ref suffix is budgeted before a topic is truncated, so the reference
  survives the character limit instead of being cut off it
  ([#269](https://github.com/fclairamb/solidping/issues/269))
  ([e662950](https://github.com/fclairamb/solidping/commit/e662950a77a9170e6df4fff9eeeb95e76ac97f21))
* **cli:** the entitlements source enum is converted before concatenation rather than formatted
  as its underlying value ([#269](https://github.com/fclairamb/solidping/issues/269))
  ([e662950](https://github.com/fclairamb/solidping/commit/e662950a77a9170e6df4fff9eeeb95e76ac97f21))


### Miscellaneous Chores

* release 0.19.0 ([#270](https://github.com/fclairamb/solidping/issues/270))
  ([168f5a2](https://github.com/fclairamb/solidping/commit/168f5a27e8f31b1eae8386f99003cfc24a5d8ecf))

## [0.18.3](https://github.com/fclairamb/solidping/compare/v0.18.2...v0.18.3) (2026-08-26)


### Bug Fixes

* **dash0:** the region picker shows which regions can actually run a browser check. Workers
  have advertised a `browser` capability for a while and the regions API aggregates it per
  region, with the same three-state semantics as IPv6 — but the dashboard rendered none of it,
  so picking regions for a browser check was guesswork. It now renders as a single icon, because
  a second text badge beside the IPv6 one would crowd the picker: the state lives in the icon's
  color and the tooltip. "Unknown" stays distinct from "no" — a region with no live worker, or
  one running an older agent, may well support browser checks, and saying "no" would be wrong.
  It is a hint, never a gate: nothing is hidden, filtered or disabled, and the worker remains
  the authority at run time. Shown in the check form's region picker and on the private
  locations page ([#265](https://github.com/fclairamb/solidping/issues/265))
  ([22d968a](https://github.com/fclairamb/solidping/commit/22d968a988faf2527943a77dad17388f61d589a0))
* **openapi:** `/openapi.yaml` is served with the requesting host as its server rather than a
  hardcoded `https://solidping.io`. The interactive explorer already rewrote the list in the
  browser, but the raw spec is what code generators, Postman and agents read, and they have no
  such hook — so a spec fetched from a self-hosted instance, a custom domain or localhost
  pointed every generated client at the wrong host. The origin is now derived per request,
  honouring `X-Forwarded-Proto` behind a proxy; the cloud stays listed as a second entry and is
  never duplicated when the origin already is the cloud; and a `Vary` keeps a shared cache from
  handing an `http://` spec to an `https://` client
  ([#265](https://github.com/fclairamb/solidping/issues/265))
* **http:** embedded files are served with a real `Content-Type`. The shared helper passed a
  whole path to `mime.TypeByExtension`, which takes an extension, so it resolved to nothing for
  every file — and wrote that empty string through as the header, which is worse than omitting
  it, because an explicitly-set `Content-Type` suppresses Go's own content sniffing. `/openapi`
  was serving its HTML genuinely untyped as a result. The YAML type is pinned explicitly rather
  than read from the host's mime database, which answers differently on Linux and macOS and
  would otherwise make the header depend on the build machine
  ([#265](https://github.com/fclairamb/solidping/issues/265))
* **docs:** the migration guide's links to the API reference resolve again, pointing at the
  generated reference's own index page instead of a category page that no longer exists
  ([#265](https://github.com/fclairamb/solidping/issues/265))

## [0.18.2](https://github.com/fclairamb/solidping/compare/v0.18.1...v0.18.2) (2026-08-25)


### Bug Fixes

* **email:** transactional mail is branded, and no longer mangled by real mail clients. Every
  message now wears the organization's logo (the status page's for subscriber mail, none at all
  under white-label) and carries a preheader, so the inbox preview line stops scraping the
  wordmark or a raw URL. Subjects and plaintext parts render through `text/template`: a check
  named "Search & Discovery" reached the inbox as "Search &amp; Discovery" — in the subject line
  — while the HTML part keeps escaping as it must. The palette is declared light-only, because
  Apple Mail, Outlook.com and Gmail on Android auto-invert an undeclared one, recoloring the
  status banner that carries an incident alert's entire meaning. The uptime report built its
  fact grid from unstyled `<th>` cells, which rendered centered, unpadded and ragged; it now
  uses the styled label/value grid the rest of the mail shares. Alerts lead with the figure they
  are about — total downtime, burn rate, budget remaining — timestamps carry their zone,
  durations read "15m" rather than "15m0s", the incident UUID moved from a table row to a
  support footnote, and action buttons stack full-width on a phone. Gradients, elevation and
  state color throughout, each paired with the flat fallback Outlook needs. A dev-only catalog
  at `/api/mgmt/email-preview` (Test → Emails in the dashboard) renders every template through
  the same formatter the mailer uses ([#258](https://github.com/fclairamb/solidping/issues/258))
  ([b55b8b4](https://github.com/fclairamb/solidping/commit/b55b8b45c5d9cf2613740f937889d8513dbdcfca))
* **deps:** update Go dependencies (non-major), including `aws-sdk-go-v2/config` v1.32.39 and
  `posthog-go` v1.24.1 ([#256](https://github.com/fclairamb/solidping/issues/256))
  ([4c114c0](https://github.com/fclairamb/solidping/commit/4c114c0a80b2267d7702f1cf1ca0dd1c52729691)),
  ([#259](https://github.com/fclairamb/solidping/issues/259))
  ([b7074c5](https://github.com/fclairamb/solidping/commit/b7074c563161dc1fb0f996c879fa87d2062fdd5a)),
  ([#260](https://github.com/fclairamb/solidping/issues/260))
  ([441eb21](https://github.com/fclairamb/solidping/commit/441eb21d3343a7d175362002cfec4894335ee677)),
  ([#261](https://github.com/fclairamb/solidping/issues/261))
  ([f4daee9](https://github.com/fclairamb/solidping/commit/f4daee9714bb903a97d8ee0b0a4c21eb9a848ab7))

## [0.18.1](https://github.com/fclairamb/solidping/compare/v0.18.0...v0.18.1) (2026-08-25)


### Bug Fixes

* **dash0:** the response-time chart no longer says "No data available" while it is still
  loading — on first paint and on every day → week → month switch. `useChartWindowResults`
  gained an `isEmptyPending` signal, so the terminal empty state is gated on the whole two-pass
  window having settled rather than on pass 1 alone, while the progressive render keeps drawing
  rollups in the very same DOM node as raw merges in. The chart-window suite is also frozen
  against the wall clock instead of racing it: a fixture sampling `Date.now()` once per region
  could straddle a millisecond boundary and reorder the merged series, turning one assertion
  unsatisfiable and its `waitFor` into a guaranteed timeout
  ([#255](https://github.com/fclairamb/solidping/issues/255))
  ([2175fd4](https://github.com/fclairamb/solidping/commit/2175fd456cfe05a9d1335284a6b5819d62026b34))
* **deps:** update github.com/dop251/goja digest to 58e940e
  ([#253](https://github.com/fclairamb/solidping/issues/253))
  ([27a5915](https://github.com/fclairamb/solidping/commit/27a59157cb037e8a881c6b729e6408909b03a453))

## [0.18.0](https://github.com/fclairamb/solidping/compare/v0.17.0...v0.18.0) (2026-08-25)


### Features

* **discord:** a first-class Discord bot, not just a webhook. Install it into a server, map
  servers to organizations, and get incidents as bot-owned threads that edit in place and carry
  acknowledge and comment buttons. Org members map to Discord identities so on-call mentions
  reach the right person, comments posted in the thread are ingested back onto the incident
  through a Gateway supervisor, slash-command and mention dispatch is transport-agnostic, and
  every inbound interaction is Ed25519-verified with stale and unsigned requests rejected. Ships
  with a bot settings panel and a server-admin page in the dashboard
  ([#246](https://github.com/fclairamb/solidping/issues/246))
  ([87b33d7](https://github.com/fclairamb/solidping/commit/87b33d70e126be02f3aef8275708310e415fcb6a))
* **audit:** an organization audit log. Every session-minting path, membership change, token
  operation, config apply, and escalation / on-call / maintenance / integration / status-page
  mutation emits a typed event carrying actor metadata and a normalized source address. Payload
  redaction fails closed on anything it does not recognize, failed logins are flood-controlled,
  and retention is swept by a cleanup job. The events API gained family, type, actor, target and
  admin-only IP filters plus working cursors; the dashboard gained an admin-gated audit page;
  and every event family has a human identity in all four locales
  ([#246](https://github.com/fclairamb/solidping/issues/246))
* **slo:** burn-rate alerting on SLOs. Define an alert policy over an SLO and get paged when the
  error budget burns too fast, evaluated over multiple windows against a shared evaluator. Burn
  incidents are a distinct incident kind rather than a check failure, with their own lifecycle
  entry points, their own email and Slack templates, and a periodic sweep job. The dashboard
  gained an SLO alerting section, a burning badge and a policy edit route
  ([#246](https://github.com/fclairamb/solidping/issues/246))
* **diagnostics:** MTR-style path tracing on network failures. A pure-Go path prober with a
  privilege ladder traces the route when a network-reachability failure opens an incident, so
  the incident shows where the packets actually stopped. Exposed as an org-level default plus a
  per-check policy, rendered on the incident and on the onset result page, and pinned
  never-public ([#246](https://github.com/fclairamb/solidping/issues/246))
* **support:** a support inbox. Inbound human messages are captured from email, WhatsApp,
  Telegram, SMS, Slack DMs and Discord DMs into threads and messages, with idempotent capture,
  abuse ceilings and a mailbox mirror. Replies go back out through per-provider adapters and
  take their delivery status from the existing provider callbacks, and instance support Reply-To
  is classified fail-closed per template. Ships with a retention job, org-deletion detach, an
  OpenAPI-documented API and a `/support` inbox in the dashboard
  ([#246](https://github.com/fclairamb/solidping/issues/246))
* **email:** the JMAP inbox consumer is safe to run more than once — inbound mail is
  deduplicated by `Message-ID` before insert, claimed by archiving it before processing, and the
  consumer runs under a Postgres advisory lock
  ([#246](https://github.com/fclairamb/solidping/issues/246))
* **status-pages:** branding and private pages. Upload a per-page logo and favicon (gated by a
  white-label entitlement), password-protect a page behind an unlock cookie, and let visitors
  subscribe over webhook or Slack. Branding moved into settings, and public assets are
  authorized by file topic ([#246](https://github.com/fclairamb/solidping/issues/246))
* **incidents:** screenshots of what the browser saw. Browser checks can opt into capturing a
  screenshot on failure, persisted when the incident opens and rendered in the dashboard. Built
  on a new generic attachment rail (`files.topic` / `files.details`) with an agent upload
  endpoint, an out-of-band upload frame, a bounded TTL'd capture LRU for deported agents, orphan
  reaping, and attachments pinned out of public payloads
  ([#246](https://github.com/fclairamb/solidping/issues/246))
* **incidents:** acknowledgement now has a face. The acknowledging actor is resolved and
  exposed, every paged channel is notified that the incident was acknowledged (Telegram
  included), and the dashboard and the organization events feed both name who acknowledged it
  ([#246](https://github.com/fclairamb/solidping/issues/246))
* **incidents:** flapping is visible. `flap_level` is recorded and exposed on create and reopen,
  checks carry a live `flapState`, and the dashboard shows a flapping state on check detail plus
  a "flapping ×N" badge on the incidents list and detail, alongside the actual reopen-cooldown
  window ([#246](https://github.com/fclairamb/solidping/issues/246))
* **incidents:** check groups are handled as groups. Active group incidents are closed and
  member-row incident binding stopped, status pages consolidate group members into a single
  public entry, the dashboard groups active incidents by check group at read time, and hard
  children are re-evaluated when a parent incident opens
  ([#246](https://github.com/fclairamb/solidping/issues/246))
* **custom-domain:** an explicit custom-domain lifecycle — a stored-cert handshake, a legible
  503 while the domain is not ready, a grace and re-promotion sweep, a demotion alert (including
  demotions reached through Verify), and DNS diagnostics surfaced in the dashboard
  ([#246](https://github.com/fclairamb/solidping/issues/246))
* **regions:** a server-scope region migration API with stale-region reconciliation at startup,
  plus ghost-region detection behind `GET /system/regions/health`
  ([#246](https://github.com/fclairamb/solidping/issues/246))
* **watchdog:** the platform monitors itself. A detector package feeds per-detector anomaly
  gauges through Prometheus, driven by an hourly platform-watchdog job with delivery and
  parameter validation ([#246](https://github.com/fclairamb/solidping/issues/246))
* **auth:** flagged accounts are forced through a password rotation, with a dedicated rotation
  screen in the dashboard ([#246](https://github.com/fclairamb/solidping/issues/246))
* **auth:** stale SSO provider links heal themselves. A soft-deleted organization used to leave
  its Discord guild or Slack team link alive, which permanently bricked login for everyone in
  that guild — the stale link is now cleared and re-linked on the next sign-in, and the same
  fallback covers user links across all nine connectors
  ([#246](https://github.com/fclairamb/solidping/issues/246))
* **import:** UptimeRobot as an import source, with a golden-tested converter and a dashboard
  source picker ([#246](https://github.com/fclairamb/solidping/issues/246))
* **performance:** result and chart queries seek instead of scan. Result blobs are skipped when
  unrequested, the keyset cursor seeks by row value, the chart fetch is split at the raw/rollup
  boundary into parallel tier queries (and still seeks on SQLite), a per-check per-tier
  recent-results filter cannot ask for a mixed tier, status-page response times are fetched per
  check and per tier instead of scanning results, raw-tier queries are clamped to the retention
  band and report the effective window, and status-page cache directives derive from page
  visibility ([#246](https://github.com/fclairamb/solidping/issues/246))
* **dash0:** faceted status and type filters on the checks list, a check filter on the incidents
  list, documentation links across SLOs, badges, discovery, events and dependencies, incident
  timestamps rendered in local time with UTC on hover, invitation email delivery status led by
  the address with the link as fallback, and every auth method a session can carry is labelled
  ([#246](https://github.com/fclairamb/solidping/issues/246))


### Bug Fixes

* **audit:** every session-minting path is recorded, not just password logins; redaction fails
  closed on unrecognized payload value types and keeps pointer-valued fields; the events cursor
  gained a uid tie-break; the OAuth grant path is audited and the guard widened past the auth
  package; and an OAuth grant presented by the wrong client is recorded as token misuse
  ([#246](https://github.com/fclairamb/solidping/issues/246))
* **traceroute:** an HTTP response stall is no longer labelled a connect timeout, the connection
  phase resets at dial start so a redirect chain keeps a real connect timeout, a panic on either
  trace goroutine is recovered, the per-check policy survives export, import and clone, and an
  agent-uploaded capture is stamped with the probing region
  ([#246](https://github.com/fclairamb/solidping/issues/246))
* **support:** `SP_SUPPORT_RETENTION_DAYS=0` genuinely means keep forever, an abuse-ceiling drop
  counts as throttled rather than failed, and the re-scan path fails closed with the dedup
  lookup scoped to the org index ([#246](https://github.com/fclairamb/solidping/issues/246))
* **charts:** the tier merge is keyed on org and check so navigation cannot serve stale rows,
  the seam is anchored on the bucket edge with the chart window resolved once, and
  same-`period_start` rollup points get a uid DESC tie-break
  ([#246](https://github.com/fclairamb/solidping/issues/246))
* **status-pages:** public incident history is cached by visibility, and public pages no longer
  vary on `Cookie` ([#246](https://github.com/fclairamb/solidping/issues/246))
* **notifications:** browser push notifications are incident-aware, escalation Slack DMs address
  the check by name and number with an incident link, and the agent websocket subscribes to
  `check.created` before announcing the connection
  ([#246](https://github.com/fclairamb/solidping/issues/246))
* **checks:** the 100th auto-slugged check for one host no longer 500s, and `validating` is
  accepted in the status filter ([#246](https://github.com/fclairamb/solidping/issues/246))
* **db:** generic attachments moved out of the already-released migration 014 into a new 015
  ([#246](https://github.com/fclairamb/solidping/issues/246))
* **config:** a hostname-derived worker slug is slugified instead of refused, and the
  fixed-point property holds by construction
  ([#246](https://github.com/fclairamb/solidping/issues/246))
* **dash0:** the login page no longer unmounts mid-org-picker redirect, `apiFetch` tolerates an
  empty body under any status rather than only 204, breadcrumb leaves resolve for every
  Organization tab and deep route, the SSL check type is labelled TLS across all surfaces, and
  an empty check duration renders a literal em dash
  ([#246](https://github.com/fclairamb/solidping/issues/246))
* **docs:** the API reference index is served at `/docs/api`
  ([#246](https://github.com/fclairamb/solidping/issues/246))
* **slack:** register the login callback in the prod manifest
  ([#251](https://github.com/fclairamb/solidping/issues/251))
  ([32fae86](https://github.com/fclairamb/solidping/commit/32fae86cc55e78180e4febb53df03e5dbe394f59))

## [0.17.0](https://github.com/fclairamb/solidping/compare/v0.16.2...v0.17.0) (2026-08-20)


### ⚠ BREAKING CHANGES

* **notifications:** Opsgenie is removed and replaced by PagerDuty. Migration 015 hard-deletes
  existing Opsgenie integrations on upgrade — recreate them as PagerDuty integrations using an
  Events API v2 routing key ([#240](https://github.com/fclairamb/solidping/issues/240))
  ([749f108](https://github.com/fclairamb/solidping/commit/749f108c17ee4a318dad935a26f44c1822b385c0))
* **api:** the results list endpoint no longer returns `pagination.total`, `nextCursor` or
  `hasMore`. They were never populated with real values; clients paginate with `limit` plus the
  returned page size ([#240](https://github.com/fclairamb/solidping/issues/240))


### Features

* **slo:** service level objectives, end to end. Define an SLO over a check or a group with a
  rolling or calendar window, and get its status, its error budget, and how that budget burns
  down over time. The budget math is DST-safe across calendar windows, maintenance is tagged at
  ingest so planned downtime never eats the budget, and the burn-down series accrues consumption
  per step so it can only ever fall. Ships with SLO list, detail and edit pages in the
  dashboard, an SLO coverage chip on checks, and a `maxSlos` entitlement
  ([#240](https://github.com/fclairamb/solidping/issues/240))
  ([749f108](https://github.com/fclairamb/solidping/commit/749f108c17ee4a318dad935a26f44c1822b385c0))
* **slo:** scheduled uptime reports — attach a recurring email digest to an SLO. Schedule CRUD,
  a test-send button, the delivery job, and an email template carrying `List-Unsubscribe`
  headers and a per-recipient unsubscribe link
  ([#240](https://github.com/fclairamb/solidping/issues/240))
* **status-pages:** incident publications. An incident on a status page is now a first-class,
  editable overlay on top of the underlying check incident: publish or unpublish by hand, or let
  the page auto-publish after a debounce, with a per-resource override. Resolve and relapse stay
  in sync with the real incident, subscribers are fanned out to, and webhook events fire.
  status0 renders active publications with a severity banner, affected-component badges and a
  collapsible incident history; dash0 gets the page settings, the publish/unpublish block and a
  dedicated publication editor route. Also exposed as MCP tools
  ([#240](https://github.com/fclairamb/solidping/issues/240))
* **incidents:** "What the probe saw" — a check can opt in to capturing the failing HTTP
  response, which is persisted when the incident opens or reopens and shown as a diagnostics
  card. The capture rides a dedicated Diagnostics channel, separate from `Output`, and is
  deliberately kept out of the assertion body, so turning it on can never move a verdict
  ([#240](https://github.com/fclairamb/solidping/issues/240))
* **notifications:** PagerDuty (Events API v2) as a notification sender, replacing Opsgenie
  across the backend, the dashboard and the docs
  ([#240](https://github.com/fclairamb/solidping/issues/240))
* **notifications:** Matrix as an org-level notification integration
  ([#240](https://github.com/fclairamb/solidping/issues/240))
* **checkers:** browser checks can run against a remote CDP Chrome (`checkers.browser.cdp_url`,
  `checkers.browser.chrome_path`), with a concurrency cap and a per-region browser capability
  reported by the workers themselves. Creating a browser check in a region whose workers report
  no headless Chrome now warns at creation time, and the dashboard surfaces that warning under
  the region picker ([#240](https://github.com/fclairamb/solidping/issues/240))
* **smtp:** send-mode SMTP checks submit a real probe email and pair it with delivery, with the
  matching form fields and delivery-pairing UI in the dashboard
  ([#240](https://github.com/fclairamb/solidping/issues/240))
* **auth:** change your password from the dashboard — an authenticated
  `POST /api/v1/auth/change-password` endpoint and a Password card on the account security page,
  rate limited and sparing the current session
  ([#240](https://github.com/fclairamb/solidping/issues/240))
* **agents:** every agent now reports its build version over the wire. It is stored, exposed in
  `AgentResponse`, and shown in the dashboard flagged when it drifts from the server's.
  Long-revoked agents are purged by the `agent_gc` sweep, and a second `DELETE` purges an
  already-revoked agent immediately ([#240](https://github.com/fclairamb/solidping/issues/240))
* **db:** a startup migration-integrity guard catches migrations whose content changed after
  they were recorded as applied — the exact failure that silently skipped migration 013 and left
  `workers.capabilities` missing on a running instance. It has a `warn` mode
  (`db.migration_guard_mode`), a self-healing migration 014, and a `solidping migrate repair`
  CLI command ([#240](https://github.com/fclairamb/solidping/issues/240))
* **results:** abandoned probes are reaped into a dedicated `abandoned` status instead of
  lingering as `created` or `running`. They are excluded from availability, declared in the
  OpenAPI enums, and rendered as a neutral state in both frontends
  ([#240](https://github.com/fclairamb/solidping/issues/240))
* **observability:** slow SQL queries now WARN with a callsite label, and a results row-count
  gauge refreshes on the aggregation job's cadence. The threshold is configurable through
  `db.slow_query_threshold` / `SP_DB_SLOW_QUERY_THRESHOLD`, defaulting to 500ms
  ([#240](https://github.com/fclairamb/solidping/issues/240))
* **sentry:** every 5xx from the handler error funnel is reported, check and job panics carry
  their identifying tags, and the recovery middleware that the panic path was re-panicking into
  now exists — mounted inside the request timeout rather than above it. The environment defaults
  to the run mode, and `SP_SENTRY_TRACES_SAMPLE_RATE` is bound with an explicit default
  ([#240](https://github.com/fclairamb/solidping/issues/240))
* **dash0:** the TOTP QR code is rendered client-side instead of relying on a field that was
  never populated ([#240](https://github.com/fclairamb/solidping/issues/240))
* **dash0:** entity search in the command palette, plus the sidebar pages that were missing from
  it; a persistent add-check button on the group header; unified Refresh placement and empty
  states across the list pages; and the SMS mode panel moved to the bottom of integrations,
  collapsed by default ([#240](https://github.com/fclairamb/solidping/issues/240))
* **dash0:** check-type badges and icons are driven from a single canonical check-type identity
  registry at every call site, the discovery page included
  ([#240](https://github.com/fclairamb/solidping/issues/240))
* **checkjs:** JS sub-checks refuse check types the server has disabled
  ([#240](https://github.com/fclairamb/solidping/issues/240))
* **analytics:** serve PostHog capture first-party through /ingest
  ([#235](https://github.com/fclairamb/solidping/issues/235))
  ([b9f6858](https://github.com/fclairamb/solidping/commit/b9f6858eb60131cd1cbb333d0c4c8f2ac5a5896e))


### Performance

* **availability:** the per-check availability endpoint walked its five periods in a plain loop,
  so the call cost the *sum* of ten DB round trips (~8s measured). It now fans out through a
  bounded `errgroup` that writes by index, so the response keeps the requested order, with a
  period-count cap ([#240](https://github.com/fclairamb/solidping/issues/240))
* **incidents:** the incidents list did N+1 enrichment queries — a `limit=50` page cost ~900ms.
  Member enrichment is now opt-in via `with=members`, and what remains is batched into at most
  three queries per page regardless of page size
  ([#240](https://github.com/fclairamb/solidping/issues/240))
* **uptime-bar:** availability is split into tier-aligned raw and rollup queries, with the raw
  retention resolved from the live performance parameters and the raw row cap sized from the
  org's measured probe rate ([#240](https://github.com/fclairamb/solidping/issues/240))


### Bug Fixes

* **smtp:** `mail_from` is validated as a real address, closing an SMTP/header injection hole
  ([#240](https://github.com/fclairamb/solidping/issues/240))
  ([749f108](https://github.com/fclairamb/solidping/commit/749f108c17ee4a318dad935a26f44c1822b385c0))
* **checks:** auto-slug races on create and clone are resolved instead of surfacing a raw
  `23505` ([#240](https://github.com/fclairamb/solidping/issues/240))
* **checkhttp:** JSONPath assertions are evaluated on checks that have no body matcher
  ([#240](https://github.com/fclairamb/solidping/issues/240))
* **notifications:** deleting a notification route deletes its contact with it, and dangling
  routes are cleaned up in the v0.17.0 migration
  ([#240](https://github.com/fclairamb/solidping/issues/240))
* **sqlite:** the post-006 unique index survives the 016 table rebuild
  ([#240](https://github.com/fclairamb/solidping/issues/240))
* **api:** the results list joins checks so `with=checkSlug,checkName` is actually populated,
  and every result status the server emits is declared in the schema
  ([#240](https://github.com/fclairamb/solidping/issues/240))
* **status0:** the availability-bar tooltip no longer goes stale when moving onto an adjacent
  segment, and incident failure snapshot blocks get a destructive tint
  ([#240](https://github.com/fclairamb/solidping/issues/240))
* **dash0:** the 2FA temp token is sent as a Bearer header during login verify, duplicate
  empty-state CTA buttons are gone from six list pages, picker labels resolve, and SLO slugs
  auto-generate ([#240](https://github.com/fclairamb/solidping/issues/240))
* **blast-radius:** the table rendered raw 36-char check UUIDs and overflowed a 375px viewport.
  Names are hydrated and truncated, rows link to both the child incident and the check, and the
  missing locale keys are filled in across all four languages
  ([#240](https://github.com/fclairamb/solidping/issues/240))
* **deps:** update go dependencies (non-major)
  ([#243](https://github.com/fclairamb/solidping/issues/243))
  ([29a25af](https://github.com/fclairamb/solidping/commit/29a25aff339e0918eb71957689f514d98695965d))
* **deps:** update module github.com/arran4/golang-ical to v0.3.6
  ([#242](https://github.com/fclairamb/solidping/issues/242))
  ([5d53ff8](https://github.com/fclairamb/solidping/commit/5d53ff8bb35f80b11e826622ed94207d364568b2))
* **deps:** update module github.com/rabbitmq/amqp091-go to v1.14.0
  ([#241](https://github.com/fclairamb/solidping/issues/241))
  ([7fd51a3](https://github.com/fclairamb/solidping/commit/7fd51a36dd0284a50c81e826b49308ad43d24d09))
* **deps:** update module github.com/stretchr/testify to v1.12.0
  ([#236](https://github.com/fclairamb/solidping/issues/236))
  ([763543f](https://github.com/fclairamb/solidping/commit/763543f070701d8b75972cd022245ef7264192c6))

## [0.16.2](https://github.com/fclairamb/solidping/compare/v0.16.1...v0.16.2) (2026-08-16)


### Bug Fixes

* **status0:** the response-time graph of a multi-region check rendered **blank**. Regions do
  not sample in lockstep — each worker has its own second of the minute, so five regions
  checking every minute produce five distinct timestamps per minute. Plotting keyed those
  timestamps exactly, which turned 500 samples into 500 rows holding one region's value and four
  gaps, and since a gap in the data is deliberately drawn as a gap rather than as a straight
  line across an outage, no series ever had two adjacent points to draw a line between. The
  graph was there; it just had nothing to draw. Samples are now grouped into shared slots sized
  from the finest sampling interval across the regions, which also repairs the tooltip — it
  could previously only ever name one region, whichever one happened to own the timestamp under
  the cursor. A lone sample with gaps on both sides now draws a point, so data can no longer be
  present and invisible ([#233](https://github.com/fclairamb/solidping/issues/233))
  ([e66443e](https://github.com/fclairamb/solidping/commit/e66443e7a2e8c12786f436279b232305ba462d8b))
* **status0:** the availability bar spaced its day blocks unevenly. Thirty blocks and a fixed
  gap cannot divide an arbitrary card width — 30 blocks in a 686px row is 19.97px each — and
  browsers paint element backgrounds on whole device pixels, so they held the gaps and took the
  fraction out of the blocks. Measured across 61 widths in both Chrome and WebKit, that is a
  full pixel of width difference between blocks, and it is worst at a fractional device pixel
  ratio (browser zoom, or a scaled display), where it lands on roughly every other block. A thin
  block reads as extra space beside it, which is what made the row look ragged. The bar is drawn
  as a single SVG now: the blocks are shapes rather than boxes, so they keep their exact
  fractional geometry and are antialiased instead of snapped, and the measured spread drops from
  1.50 to 0.25 device pixels

## [0.16.1](https://github.com/fclairamb/solidping/compare/v0.16.0...v0.16.1) (2026-08-16)


### Bug Fixes

* **deps:** update module github.com/urfave/cli/v3 to v3.11.0
  ([#229](https://github.com/fclairamb/solidping/issues/229))
  ([ef34e53](https://github.com/fclairamb/solidping/commit/ef34e53a414ec27c780e0079787cb1f7a8c7d917))

## [0.16.0](https://github.com/fclairamb/solidping/compare/v0.15.1...v0.16.0) (2026-08-16)


### Security — ⚠ Breaking

* **api:** `POST /api/v1/orgs/:org/jobs` is closed down, and this **breaks any script that used
  it to enqueue a job type other than `sleep`**. The endpoint accepted *any* registered job type
  from *any* authenticated org member, including a read-only `viewer`. Two of those types are
  directly abusable: `email` sends attacker-authored HTML through the deployment's own SMTP
  sender — a phishing primitive wearing the install's From: address and its SPF/DKIM alignment,
  to unconstrained recipients — and `webhook` issues arbitrary server-side HTTP requests with
  attacker-chosen method, headers and body, i.e. SSRF against cloud metadata endpoints,
  cluster-internal services and the API's own loopback. The route now requires **org admin** and
  accepts only **allowlisted** job types, the allowlist being `sleep` alone; everything else is
  refused with 403. It is an allowlist, not a blocklist, so a job type added later stays closed
  until someone opts it in deliberately. Nothing first-party used the endpoint for those types —
  the dashboard's jobs views are read-only, and SolidPing's own transactional mail, test API and
  schedulers enqueue through the job service directly, which is deliberately not subject to the
  allowlist and keeps full access to every type. The one first-party caller is
  `solidping jobs create --type …`, which is now equally limited to `sleep` and says so in its
  help. While here, the handler's status mapping was fixed: a malformed config or an unknown job
  type was reported as **500 `INTERNAL_ERROR`**, and is now **400 `VALIDATION_ERROR`**; only
  genuine infrastructure failures remain 500

### Security

* **entitlements:** the `#bt=` upgrade token appended to the dashboard's upgrade link is now
  minted with its own dedicated HS256 secret instead of reusing
  `entitlements.billing_inbound_secret`. That bearer travels on every service call between the
  billing service and this one, so a credential with the broadest exposure was also the power to
  mint an upgrade token for *any* organization — a leak that should have cost one service call
  instead granted plan escalation across the whole deployment. The two are now separate
  parameters, and both ends prefer the new secret while still accepting the old one, so deploy
  order does not matter. Migration is: ship this (nothing moves — the fallback mints exactly as
  before, warning once per process), generate one new secret and set it on both sides, confirm
  the fallback warning has stopped, then turn the legacy path off on billing. **Only that last
  step closes the exposure** — the ones before it make it closeable. Setting both parameters to
  the *same* value logs an ERROR at boot and still starts, rather than silently collapsing back
  into the shape being fixed

### Features

* **checks:** a new **prometheus** check type, in two modes. *Scrape* pulls a metrics endpoint
  and grades a named metric; *promql* runs a query against a Prometheus server and grades the
  result. Both support graded warning/critical thresholds in either direction, so "under 10 is
  critical" reads as naturally as "over 90 is critical", and the response body is capped at 5 MB
  so a runaway exposition page cannot exhaust a worker
  ([#226](https://github.com/fclairamb/solidping/issues/226))
  ([a5ee7c4](https://github.com/fclairamb/solidping/commit/a5ee7c4397499f9d5d216164b6bba12859c464b0))
* **checks:** domain expiration is resolved over **RDAP**, falling back to WHOIS only when RDAP
  is unavailable. RDAP returns structured JSON with a real date field, where WHOIS is
  unstructured text whose layout differs per registry — which is why expiry parsing was the
  fragile part of the check. The lookup method is selectable per check from an Advanced field,
  and domain checks gained the same warning/critical day tiers the SSL check already had, so
  "expires in 30 days" can warn long before it becomes an outage
* **checks:** check periods can exceed 24 hours — one week, two weeks and 30 days join the
  existing intervals. Certificate and domain-expiry checks do not need to run every minute, and
  the scheduler, aggregation and availability calculations were each proven against long periods
  rather than assumed to handle them
* **regions:** workers self-probe their IPv4 and IPv6 egress and report it, and a region's
  capability is aggregated from its live workers as a genuine **three state** — yes, no, or
  *unknown*. Unknown never collapses into no: a region served by an agent that predates
  capability reporting would otherwise be advertised as IPv6-incapable, and users would avoid
  regions that work perfectly well. A check targeting IPv6 from a region reporting no v6 egress
  **warns and still runs** — the capability is advertisory, and nothing about it gates
  execution. The dashboard surfaces the advertised egress at the point where the region is
  actually chosen
* **integrations:** incident comments fan out through the notification pipeline, so a comment
  written in one place reaches the others instead of being visible only where it was typed.
  Slack comment ingestion is explicit by default — an incident channel is a conversation, and
  silently promoting every message in it to an incident comment is rarely what anyone wants —
  with an explicit `/comment` command on both Slack and Telegram, the Telegram one resolving
  org-qualified incident references
* **sms:** SMS and voice can be configured at the **instance** level, in two modes. Either the
  deployment provides a shared sender that organizations use as-is, or an organization brings
  its own provider credentials and overrides it. Resolution order between the two is pinned by
  tests rather than left to precedence-by-accident. Adds an OVH SMS client with its
  delivery-receipt endpoint, and instance-level spend guards that are checked *before* the
  per-org reservation — a guard applied after the reservation is a guard that has already let
  the spend through. The guards also cover verification and test sends, which are the two paths
  most likely to be used to probe a deployment's limits
* **sms:** outbound SMS carries the A2P 10DLC opt-out disclosure required for US messaging
* **entitlements:** the SaaS free-tier check rate rises to 10 per minute
* **dash0:** form controls have their own `--control` surface token instead of rendering the
  exact same colour as the page behind them, and the segmented control was extracted into a
  shared `SegmentedControl` primitive — a raised pill on a recessed track, so the active segment
  reads as raised rather than as the darker one
* **status0:** the public status page has a dark mode, which the rest of the site has had all
  along. It follows the system preference on first paint and can be overridden from a header
  toggle that persists the choice. The default is resolved before first paint rather than after
  hydration — a status page is the one surface people open at 3am specifically because something
  is broken, and a white flash on a dark phone is a poor way to greet them. `theme-color` metas
  are set for both schemes so the browser chrome matches, and the response-time colouring and
  the subscribe widget's success and error states were moved onto design tokens so they stay
  legible in both themes instead of being hard-coded for light
  ([#224](https://github.com/fclairamb/solidping/issues/224))
  ([54b97bd](https://github.com/fclairamb/solidping/commit/54b97bd0491f31191d8a444a4252de1b9308a337))
* **status-pages:** response-time graphs plot one series per region instead of averaging every
  region into a single line. A check running from three continents was previously drawn as one
  curve, which hid exactly the thing a multi-region check exists to reveal — that one region is
  slow while the others are fine. Grouping happens server-side within the same point budget, so
  a page with many regions stays as cheap to render as before, and the incident strip rolls a
  period up by worst-status-wins rather than by whichever result happened to be last
* **status0:** the status page hero, header and typography were restyled to match the rest of
  the product
* **integrations:** Telegram contacts paged for an incident are now told when it ends. Being
  woken by an alert and never hearing that the outage resolved is the failure mode that teaches
  people to stop trusting the pager. The resolution notice is delivered to each chat that was
  actually paged, anchored to the original message's thread, and is exempt from the sweep that
  cancels an incident's pending ack/snooze/resolve jobs — a resolution notice cancelled along
  with the paging cycle it belongs to would never be sent at all
* **integrations:** a single Telegram chat linked to several organizations no longer routes
  commands to an arbitrary one. Incident references are rendered and parsed org-qualified,
  commands and ack button presses are dispatched across every linked org, acknowledgements are
  attributed to the right one, and contact lookups are ordered deterministically (oldest link
  first) instead of depending on row order
* **integrations:** Telegram incident alerts carry a **🔎 View** button next to **✅ Acknowledge**
  instead of burying the dashboard link in a text line at the bottom of the message. A URL
  button needs no callback verb, so this adds no new dispatch surface. Acknowledging or
  resolving an incident now edits the message down to the View button alone rather than
  stripping the keyboard entirely — the ack action becomes stale, but navigating to a resolved
  incident's history does not. The `/incidents` listing and `/incident <#ref>` detail replies
  use the same keyboard
* **email:** every transactional email is rendered through the shared template system. Five send
  sites still hand-rolled their own strings — the escalation-policy alert (plain text only, and
  it addressed the incident by its raw 36-character UUID), both test-send emails, the member
  paging nudge, and the status-subscriber confirm/update mails, which carried an entire parallel
  HTML builder duplicating what the base template already provided. All five now render through
  the formatter with proper HTML and text parts, and every template has a preview fixture so it
  can be iterated on visually
* **email:** incident emails show the incident number. Incidents have carried a short per-org
  reference (`#42`) since v0.15.0, surfaced in the dashboard, Slack and Telegram, but the four
  incident email templates never received it — so an email was the one alert you could not quote
  back at anyone. It now appears in both the subject and the details table, in the HTML and
  plaintext parts alike
* **dash0:** notification lists say which event was notified. The incident detail page's
  Notifications card, the notification detail page, the incident event log and the integration
  detail page's deliveries table all previously showed either nothing or a bare
  `incident.created` code string, so a resolved incident's card was several near-identical rows
  you had to click through one at a time. Each event type now has one canonical emoji and
  colour, applied consistently across the dashboard and aligned with what the Slack, Teams and
  Telegram surfaces already send, so one event reads the same everywhere. The emoji and tint are
  layered on the translated label rather than replacing it
* **dash0:** timestamps across the incidents and jobs pages use a shared `TimeAgo` component —
  relative by default, exact time on hover, click to copy. A relative timestamp alone ("46m
  ago") is unusable for incident analysis, where the absolute time is what you correlate against
  everything else

### Bug Fixes

* **checks:** checkers are the single owner of their default check slug, so two check types can
  no longer both claim the same one and silently de-duplicate into a surprising name.
  `checkdnsbl` and `checksip` had no default slug at all and now have one
* **sms:** the instance spend guards are evaluated before the per-org reservation rather than
  after it, and they now apply to verification and test sends too — both paths previously
  bypassed the instance ceiling entirely
* **dash0:** check-type help links resolve through a docs anchor map keyed by the raw backend
  type string rather than the frontend's `CheckType` union, so a type whose backend name differs
  from its frontend spelling links to its own documentation section instead of the top of the
  page
* **dash0:** chart tooltips, the trimmed top bars and the event dots on response-time graphs
  ([#225](https://github.com/fclairamb/solidping/issues/225))
* **custom-domains:** a status page served on a custom domain now answers `/status0` SPA routes
  and `/api/mgmt/version`, so deep links and the version probe work there as they do on the
  primary host
* **tlsedge:** an instance refuses to serve a host it no longer owns rather than continuing to
  answer for it
* **status-pages:** creating a status page without a slug generates one instead of failing
  validation
* **deps:** update go dependencies (non-major)
  ([#222](https://github.com/fclairamb/solidping/issues/222))
  ([55b475c](https://github.com/fclairamb/solidping/commit/55b475c9702c06b88656f01b8021fb8f488e19cd))
* **deps:** update module github.com/oapi-codegen/runtime to v1.7.0
  ([#228](https://github.com/fclairamb/solidping/issues/228))
  ([27a5b78](https://github.com/fclairamb/solidping/commit/27a5b78cbdbd2d579dd5640adf9e4408447eab54))
* **deps:** update module github.com/slack-go/slack to v0.29.0
  ([#227](https://github.com/fclairamb/solidping/issues/227))
  ([2b82ed8](https://github.com/fclairamb/solidping/commit/2b82ed85de6f1c1f434bbd7ed66cfe52b71583cd))

## [0.15.1](https://github.com/fclairamb/solidping/compare/v0.15.0...v0.15.1) (2026-08-14)


### Bug Fixes

* **dash0:** a maintenance window attached to no checks no longer reads as a neutral "0 checks".
  Membership resolves purely through the join table, so a window with nothing attached
  suppresses *nothing* — it is inert, not org-wide. Rendered in muted grey it looked like an
  ordinary count, which meant the one state an operator most needs to catch — a window created
  and then never pointed at anything, silently paging straight through the planned work it was
  supposed to cover — was the state the UI drew most quietly. It is now an amber warning, and a
  window whose suppression is live is marked with the pulse dot rather than a static badge
  ([#220](https://github.com/fclairamb/solidping/issues/220))
  ([6d343fa](https://github.com/fclairamb/solidping/commit/6d343fabc0e2e5f449ce61f92a0c58be3ed5569a))
* **dash0:** the escalation policy list stopped hiding the two things you actually open it to
  check. The API already returned the step count and the per-check and per-group usage, and the
  page rendered none of them — its Description and Repeats columns were, for most policies, two
  columns of em dashes. There are now Steps and Used by columns, a policy that no check or group
  references is called out as unused, and a policy with zero steps — attached to checks but
  paging nobody — carries the same amber warning as an empty maintenance window. Repeat
  intervals read as a duration ("every 15 min") instead of a raw second count
  ([#220](https://github.com/fclairamb/solidping/issues/220))
  ([6d343fa](https://github.com/fclairamb/solidping/commit/6d343fabc0e2e5f449ce61f92a0c58be3ed5569a))
* **dash0:** the events audit log is scannable. Every row previously carried a full locale
  timestamp (`8/14/2026, 12:38:30 PM`), an icon, and a badge in the same neutral outline
  regardless of what had happened — so a page of fifty events offered no way to find the one
  that mattered without reading all of them. Timestamps are now relative with the exact time on
  hover, and each badge is tinted by event family: failure and escalation red, recovery emerald,
  operator acknowledgement amber, configuration blue, onboarding violet. The tint is layered on
  the translated label rather than replacing it, and an unrecognized event type falls back to
  the plain badge instead of inventing a colour
  ([#220](https://github.com/fclairamb/solidping/issues/220))
  ([6d343fa](https://github.com/fclairamb/solidping/commit/6d343fabc0e2e5f449ce61f92a0c58be3ed5569a))
* **dash0:** the dashboard and every list view — checks, incidents, integrations, status pages,
  on-call, escalation policies, maintenance windows, events — now share one list surface: a
  card-elevated table on new neutral elevation tokens, a header tinted a step down from its
  rows, a hover tint that makes a whole row read as one target, and a single empty-state
  treatment so a list that renders nothing says so instead of showing an empty frame. Each new
  primitive is catalogued in the in-app design reference alongside the exact import line, so the
  next page starts from the shipped pattern rather than reinventing it
  ([#220](https://github.com/fclairamb/solidping/issues/220))
  ([6d343fa](https://github.com/fclairamb/solidping/commit/6d343fabc0e2e5f449ce61f92a0c58be3ed5569a))
* **dash0:** two list tables were unusable below roughly 700px. The card wrapper clips to its
  own radius, so without an inner scroll container the trailing columns and the per-row edit and
  delete buttons were not merely off-screen but unreachable on a phone; separately, uncapped
  schedule text pushed the maintenance window table wider than the viewport and scrolled the
  page body sideways ([#220](https://github.com/fclairamb/solidping/issues/220))
  ([6d343fa](https://github.com/fclairamb/solidping/commit/6d343fabc0e2e5f449ce61f92a0c58be3ed5569a))
* **dash0:** the production build works again. Four imports and a helper left behind by the
  previous UI pass were unreferenced, which fails `tsc` and so failed `bun run build` — the type
  check runs as part of the build, so this broke the build outright rather than merely warning
  ([#220](https://github.com/fclairamb/solidping/issues/220))
  ([6d343fa](https://github.com/fclairamb/solidping/commit/6d343fabc0e2e5f449ce61f92a0c58be3ed5569a))
* **dash0:** the events page keeps its type filter in the URL instead of component state, so a
  filtered view survives a refresh, can be bookmarked, and moves under browser back/forward like
  the rest of the dashboard ([#220](https://github.com/fclairamb/solidping/issues/220))
  ([6d343fa](https://github.com/fclairamb/solidping/commit/6d343fabc0e2e5f449ce61f92a0c58be3ed5569a))

## [0.15.0](https://github.com/fclairamb/solidping/compare/v0.14.0...v0.15.0) (2026-08-14)


### Features

* **incidents:** every incident now has a short, human-scale reference — `#42` — alongside its
  UUID. Nobody was ever going to type a 36-character UUID into a chat window on a phone, which
  is what blocked any typed incident command. The number is a per-organization, monotonically
  increasing column assigned at creation, concurrency-safe on both Postgres and SQLite, and
  existing incidents are backfilled oldest-first so `#1` really is the org's first incident.
  Soft-deleted incidents keep their number and numbers are never reused, so `#42` means one
  incident forever — a reused number would turn an ack typed from an old alert into an ack of
  somebody else's outage. The reference is surfaced everywhere it is useful: the API, the
  dashboard's incident list and detail, Slack messages and Telegram
  ([#217](https://github.com/fclairamb/solidping/issues/217))
  ([a8cbaf3](https://github.com/fclairamb/solidping/commit/a8cbaf3c5222526d4094430cde36a0733a9113cf))
* **integrations:** the Telegram bot is no longer notify-only. Alert messages carry an inline
  **Acknowledge** button — press it and the incident is acked through the same service path
  Slack uses, a toast confirms it, and the original message is edited in place to "✅
  Acknowledged by … at …" with the button removed. Pressing it again on an already-acked or
  resolved incident reports the current state instead of erroring. Alongside the button there is
  a typed command set — `/status` for one-line org health, `/incidents` for the open list with a
  per-incident ack button, `/ack [#ref]` (bare, with a single open incident, acks it; with
  several it lists the candidates and acks nothing), `/incident <#ref>` for the latest detail,
  and `/help` — registered via `setMyCommands` so they autocomplete in the client. Commands and
  button presses alike are refused in chats that have not been linked to an account
  ([#217](https://github.com/fclairamb/solidping/issues/217))
  ([a8cbaf3](https://github.com/fclairamb/solidping/commit/a8cbaf3c5222526d4094430cde36a0733a9113cf))
* **incidents:** an incident now records *what* caused it, not just that it happened. The
  `details` column existed but nothing ever wrote to it — meanwhile the Slack formatter was
  already reading `failure_reason` out of it and, finding nothing, captioning every alert with
  the literal "Check failed". The first failing result is now snapshotted into the incident at
  open — a copy, not a reference, because the aggregation job deletes raw results and a pointer
  to a deleted row is worthless a week later — capturing the standardized error, status, region,
  duration and the checker's own output, size-capped so a pathological payload cannot bloat the
  row. Reopening records the relapse under `last_failure` without disturbing the original cause.
  The dashboard's incident detail grows a "First failure" card (and a "Latest relapse" variant),
  and both Slack readers light up as a side effect
  ([#217](https://github.com/fclairamb/solidping/issues/217))
  ([a8cbaf3](https://github.com/fclairamb/solidping/commit/a8cbaf3c5222526d4094430cde36a0733a9113cf))
* **agents:** the TLS edge can chain to a second instance. The deployed topology has a single
  dynamic-custom-domain slot at the edge — the proxy TCP-passthroughs unknown SNI to one
  SolidPing instance, which issues certificates on demand for its own verified domains and
  dead-ends everything else. An instance can now forward a connection for a host it neither
  reserves nor serves to a configured upstream, prefixed with a PROXY protocol v2 header
  carrying the original client address, so two instances can share one edge. The fork happens
  strictly below TLS termination — the first hop never holds the second's certificates — by
  peeking the ClientHello for SNI (handling a hello split across TCP segments) and replaying
  every buffered byte onward. The plaintext `:80` listener gets the same treatment keyed on the
  `Host` header, without which the downstream could never solve an HTTP-01 challenge.
  Fail-closed throughout: no SNI, a malformed hello, or a peek timeout all stay local rather
  than being forwarded on a guess, a chain misconfigured into a cycle is refused rather than
  ping-ponging until file-descriptor exhaustion, and an unreachable upstream closes the
  connection instead of falling back to terminating a host we already decided is not ours. Off
  unless an upstream is configured ([#217](https://github.com/fclairamb/solidping/issues/217))
  ([a8cbaf3](https://github.com/fclairamb/solidping/commit/a8cbaf3c5222526d4094430cde36a0733a9113cf))

### Bug Fixes

* **dash0:** the check detail page listed the same regions in two different orders — the
  Response Times chart showed them in whatever order they first appeared in the results window,
  while the Recent Results filter sorted them alphabetically by slug. Because org-relative
  private-region slugs start with `@`, which sorts ahead of letters, a custom region jumped in
  front of the standard ones in the filter but not in the chart. Both rows now share one
  canonical order: standard regions first, then custom ones, alphabetical by display name within
  each group ([#217](https://github.com/fclairamb/solidping/issues/217))
  ([a8cbaf3](https://github.com/fclairamb/solidping/commit/a8cbaf3c5222526d4094430cde36a0733a9113cf))
* **dash0:** the check detail page no longer shows a documentation icon in its header toolbar.
  The check *edit* page already links to the same page, which is where check types are actually
  configured; on the detail page it was redundant toolbar noise
  ([#217](https://github.com/fclairamb/solidping/issues/217))
  ([a8cbaf3](https://github.com/fclairamb/solidping/commit/a8cbaf3c5222526d4094430cde36a0733a9113cf))

## [0.14.0](https://github.com/fclairamb/solidping/compare/v0.13.0...v0.14.0) (2026-08-13)


### Features

* **notifications:** Slack channel alerts can now mention the on-call person. A new
  `user_integration_identities` table records who each org member is on a given Slack workspace,
  populated by an automatic `users.lookupByEmail` match after OAuth and re-runnable from the
  integration panel, with a manual override for anyone the match misses. When the new **Mention
  the on-call person in alerts** switch is on, `incident.created` and `incident.escalated`
  prepend `<@id>` for every human target on the escalation policy's first step — the
  schedule-resolved on-call plus any direct user targets, deduplicated. Resolved and reopened
  messages stay mention-free, a member without a mapped identity degrades to a plain-text name,
  and a failure to resolve mentions never blocks the alert itself. The switch defaults on for
  newly created Slack integrations and stays off for existing ones
  ([#215](https://github.com/fclairamb/solidping/issues/215))
  ([eaa4236](https://github.com/fclairamb/solidping/commit/eaa4236755339a2b965fe5092acd640654c7c201))
* **notifications:** admins can finally see who is actually reachable. The members page gains a
  paging-coverage column showing each member's channels and whether they are verified, with an
  explicit "email fallback only" state, and the same warning badge appears next to anyone
  rostered on an on-call schedule or named as a user target in an escalation policy. The
  coverage endpoint deliberately exposes only channel *types* and verified flags — never phone
  numbers or handles. Admins can also pre-provision a phone or WhatsApp contact for a colleague
  in **unverified** state and send a "set up your paging" nudge; an admin can never create a
  verified contact nor flip one to verified
  ([#215](https://github.com/fclairamb/solidping/issues/215))
  ([eaa4236](https://github.com/fclairamb/solidping/commit/eaa4236755339a2b965fe5092acd640654c7c201))
* **agents:** private regions are now stored org-relatively (`@aws-paris` instead of
  `@acmetech/aws-paris`), so renaming an organization no longer strands its agents. Previously
  the org slug was baked into every stored region string at write time, and a rename left
  pre-existing agents and checks matching each other on the old spelling while the API
  advertised the new one — every check created afterwards sat in `validating` forever with
  nothing surfaced. A migration rewrites every stored region across agents, checks, jobs, org
  defaults, enrollment tokens and historical results, collapsing duplicate spellings, which also
  retroactively repairs installs already broken by a past rename. The legacy `@<org>/<slug>`
  form is still accepted on input for the org's own current and previous slugs, and rejected for
  anyone else's ([#215](https://github.com/fclairamb/solidping/issues/215))
  ([eaa4236](https://github.com/fclairamb/solidping/commit/eaa4236755339a2b965fe5092acd640654c7c201))
* **agents:** the tlsedge listeners speak PROXY protocol (v1 and v2), so custom domains behind a
  TLS passthrough keep the real client IP. Without it every request through the passthrough
  appears to come from the proxy's own address and per-IP rate limiting silently collapses.
  Gated behind `acme.proxy_protocol` with an explicit trusted-CIDR list: headers from a trusted
  source are honoured, headers from anywhere else are ignored rather than trusted, and enabling
  the feature with an empty CIDR list fails at startup rather than trusting everyone
  ([#215](https://github.com/fclairamb/solidping/issues/215))
  ([eaa4236](https://github.com/fclairamb/solidping/commit/eaa4236755339a2b965fe5092acd640654c7c201))
* **reliability:** the server now fails fast on a structural database fault instead of retrying
  forever. A missing table, a corrupt file or a moved database is classified once in a shared
  `db/dbfault` package — by SQLSTATE on Postgres and result code on SQLite — logged as a single
  clear line, surfaced as a 503 on `/api/mgmt/health`, and then shuts the process down so a
  supervisor can restart it and re-run migrations. Transient faults (dropped connections,
  serialization failures, lock timeouts, `too_many_connections`, admin shutdown) are unchanged
  and still retry ([#215](https://github.com/fclairamb/solidping/issues/215))
  ([eaa4236](https://github.com/fclairamb/solidping/commit/eaa4236755339a2b965fe5092acd640654c7c201))
* **dash0:** small documentation links across the dashboard. A new `DocsLink` primitive renders
  a discreet icon button in the page header, wired to the matching page under `/docs` for
  checks, incidents, on-call, status pages, custom domains, maintenance windows, private
  locations, integrations, API tokens, MCP and organization authentication. Pages with no
  genuinely relevant docs page simply don't get one
  ([#215](https://github.com/fclairamb/solidping/issues/215))
  ([eaa4236](https://github.com/fclairamb/solidping/commit/eaa4236755339a2b965fe5092acd640654c7c201))
* **dash0:** the command palette now has entries for the Organization and Account sections
  themselves, not just their sub-pages, so typing "organization" or "account" finds them
  ([#215](https://github.com/fclairamb/solidping/issues/215))
  ([eaa4236](https://github.com/fclairamb/solidping/commit/eaa4236755339a2b965fe5092acd640654c7c201))
* **dash0:** the check detail page uses a single `region` parameter shared by the chart, the
  Recent Results table and the duration stats, instead of separate `graphRegion` and
  `resultsRegion` keys that had to be set one at a time. Selecting a region anywhere scopes the
  whole page, and switching regions re-renders in place — no chart remount, no reload, no lost
  zoom ([#215](https://github.com/fclairamb/solidping/issues/215))
  ([eaa4236](https://github.com/fclairamb/solidping/commit/eaa4236755339a2b965fe5092acd640654c7c201))
* **dash0:** private-location agents show "Last seen" as a live relative time ("5m ago") that
  ticks in place, with the exact local timestamp on hover
  ([#215](https://github.com/fclairamb/solidping/issues/215))
  ([eaa4236](https://github.com/fclairamb/solidping/commit/eaa4236755339a2b965fe5092acd640654c7c201))

### Bug Fixes

* **jobs:** a job runner that hit a persistent, instantly-failing error used to spin at CPU
  speed and log every attempt — one incident filled a 460 GB disk in seventeen hours at ~30
  GB/h. Consecutive failures now back off exponentially from 100 ms to a 30 s cap with jitter,
  and repeated identical errors are logged at exponentially spaced counts with a single summary
  line on recovery. A worker parked at the cap still shuts down promptly, and a runner backing
  off no longer counts itself as available
  ([#215](https://github.com/fclairamb/solidping/issues/215))
  ([eaa4236](https://github.com/fclairamb/solidping/commit/eaa4236755339a2b965fe5092acd640654c7c201))
* **jobs:** a runner no longer retires itself when a *job's* context is cancelled. The terminal
  status write runs on a detached context that the soft-delete watcher can cancel, and the
  resulting error was indistinguishable from the worker's own shutdown — a narrow race could
  silently shrink the pool on a perfectly healthy server
  ([#215](https://github.com/fclairamb/solidping/issues/215))
  ([eaa4236](https://github.com/fclairamb/solidping/commit/eaa4236755339a2b965fe5092acd640654c7c201))
* **notifications:** an admin adding a paging contact for a member could silently de-verify a
  number that member had already verified, if the contact existed with no notification route
  attached. The duplicate check now looks the contact up by type and value rather than through
  the route join ([#215](https://github.com/fclairamb/solidping/issues/215))
  ([eaa4236](https://github.com/fclairamb/solidping/commit/eaa4236755339a2b965fe5092acd640654c7c201))
* **dash0:** a check group containing zero checks showed three skeleton placeholder rows instead
  of an empty state — and on an organization with more checks than one page, kept showing them
  indefinitely, because the group deferred to the still-loading infinite-scroll stream rather
  than the group's own server-side count
  ([#215](https://github.com/fclairamb/solidping/issues/215))
  ([eaa4236](https://github.com/fclairamb/solidping/commit/eaa4236755339a2b965fe5092acd640654c7c201))
* **dash0:** the account API-tokens toolbar wraps on narrow screens instead of squeezing the
  search field down to a few characters
  ([#215](https://github.com/fclairamb/solidping/issues/215))
  ([eaa4236](https://github.com/fclairamb/solidping/commit/eaa4236755339a2b965fe5092acd640654c7c201))
* **agents:** the e2e harness no longer tears down the database while a server it started is
  still running, and a spawned server can be told to exit with its parent instead of being
  orphaned ([#215](https://github.com/fclairamb/solidping/issues/215))
  ([eaa4236](https://github.com/fclairamb/solidping/commit/eaa4236755339a2b965fe5092acd640654c7c201))
* **deps:** update module golang.org/x/net to v0.58.0
  ([#213](https://github.com/fclairamb/solidping/issues/213))
  ([0b2a7c9](https://github.com/fclairamb/solidping/commit/0b2a7c944c9e401d0cd49263be0e6bd0253e9d33))

### Documentation

* **agents:** the private-locations identity documentation no longer tells operators to run
  `base64` inside the agent container. The shipped image is distroless — no shell, no `base64`,
  no `tar` — so `kubectl exec`, `kubectl cp` and `fly ssh console` all fail, which left
  `SP_AGENT_PRINT_KEYS` (which prints private key material to stdout, and thence to the log
  pipeline) as the de-facto only Kubernetes path. The docs now describe the two supported shapes
  — `SP_AGENT_KEYS` from an env var or a Secret — and show a working extraction route: a
  throwaway enrollment Pod sharing an `emptyDir` with an ordinary sidecar, piped straight into
  the Secret so the key material never lands in a terminal or a log
  ([#215](https://github.com/fclairamb/solidping/issues/215))
  ([eaa4236](https://github.com/fclairamb/solidping/commit/eaa4236755339a2b965fe5092acd640654c7c201))

## [0.13.0](https://github.com/fclairamb/solidping/compare/v0.12.0...v0.13.0) (2026-08-12)


### Features

* **orgs:** deleting an organization no longer logs the owner out. `DELETE /orgs/:org` now
  answers 200 with a replacement session scoped to an organization the caller still belongs to —
  omitting `organizations` entirely when none survives — and the dashboard adopts it, so the
  owner stays signed in and lands somewhere real instead of being bounced to the login screen
  holding a token for an organization that no longer exists. Co-members of the deleted org have
  their sessions revoked, and a stale token is rejected by `/auth/me` rather than half-working
  ([#212](https://github.com/fclairamb/solidping/issues/212))
  ([b90aec8](https://github.com/fclairamb/solidping/commit/b90aec8d1325b7ee0ef276b01e354a301bdd9873))
* **notifications:** every ready notification method now carries the Test button, and the
  visibility rule became generic. The dashboard used to decide per contact type — which is how a
  connected Telegram contact ended up as the one method without a Test button even after the
  backend learned to send Telegram tests. The row now shows the button for any route whose
  contact is ready to be paged (types with a setup round-trip — phone, WhatsApp, Telegram — once
  verified or connected; every other type, including future ones, from creation), and the
  backend matches: SMS tests ride the org's default Twilio connection like a verification code
  does, WhatsApp tests go out through the approved alert template with self-describing values,
  and a contact whose setup round-trip is incomplete is refused instead of tested. A structural
  test pins the rule by walking every pageable contact type through the test dispatcher and
  failing on any that reaches the "provider not configured" default
  ([#212](https://github.com/fclairamb/solidping/issues/212))
* **dash0:** a design-system pass over the surfaces that had drifted or were carrying browser
  defaults. Status badges and alerts trade saturated fills for a ~15% tint of the status color
  with the color itself as text, through new `--status-*-foreground` tokens that darken in light
  mode and lighten in dark — so a table row no longer shouts and the real alarm has somewhere to
  escalate to. Toasts stop rendering all 200 call sites identically monochrome: the surface
  stays neutral and the meaning lives in the icon hue. The 104 `font-mono` call sites get
  JetBrains Mono instead of whatever the OS shipped, with tracking-tight tabular numerals for
  large figures, and light-mode cards are lighter than the page rather than darker, so a raised
  surface reads as raised ([#212](https://github.com/fclairamb/solidping/issues/212))
* **docs:** a Data Retention page tells self-hosters how long their data actually lives — that
  results roll up raw → hour → day → month with the finer rows deleted, what the 24h/7d/2mo
  defaults mean for charts and status pages, which knobs tune them (the three
  `SP_PERFORMANCE_AGGREGATION_RETENTION_*` variables or the Server → Aggregation tab, env
  winning), and the rule that bites: raising retention never restores already-rolled-up history,
  so it has to be raised before the history is needed
  ([#212](https://github.com/fclairamb/solidping/issues/212))


### Bug Fixes

* **availability:** a 365-day or year-to-date availability window reports on the whole window
  instead of silently covering only the most recent ~2 months. The window query never read the
  terminal `month` rollups, and with the tightened default retention everything older than the
  day tier's two months lives only there; the union now includes the month tier — the tiers stay
  disjoint by construction, so nothing double-counts — and the endpoint's 12-month lookback
  rejection, a data-horizon guard the same change made obsolete, became a 10-year input-sanity
  cap, so multi-year windows are now valid
  ([#212](https://github.com/fclairamb/solidping/issues/212))
* **telegram:** the notifications page's Test button reaches Telegram. Test dispatch knew email,
  Slack and web push but had no Telegram case, so it fell through to a generic "provider not
  configured" 422 — on the one button a user presses to confirm the setup they have just
  finished, while real escalation delivery through the same contact worked. Sending a test needs
  only the bot token, matching alert dispatch, so it also works on an instance whose bot
  username is not known yet ([#212](https://github.com/fclairamb/solidping/issues/212))
* **telegram:** a bot username derived at boot is written down even when the startup lookup
  missed it. The synchronous resolver gets one `getMe` bounded to three seconds so it cannot
  delay boot; when that call lost a race with a cold DNS cache the username stayed unknown and
  nothing was persisted, so the connect surface answered "telegram is not configured" on every
  later request while the asynchronous bootstrap — which has a far more generous budget — had
  already succeeded and logged "Telegram bot ready". The bootstrap now persists what it learned,
  so the next restart resolves the username from the database with no network call at all
  ([#212](https://github.com/fclairamb/solidping/issues/212))
* **dash0:** the org-admin guard no longer strands the deleter on the dead slug. The
  organization layout bounces a non-admin to `/orgs/$org` during render, and right after an
  owner deleted their last organization the adopted replacement session is org-less and carries
  no admin role — so the guard fired on the very next render and won the race against the
  deliberate navigation to `/no-org`, landing the user on the deleted org's dashboard where
  every query 404s. The guard is skipped for an org this tab just deleted, which is exactly the
  window in which its verdict is meaningless
  ([#212](https://github.com/fclairamb/solidping/issues/212))
* **web:** the favicon and manifest resolve from the app base instead of the current SPA route.
  The links were bare relative hrefs, so on a nested route the browser asked for
  `/dash0/orgs/x/checks/favicon.svg`, got the index.html SPA fallback where it expected an
  image, and fell back to the default icon. Anchoring them at `/` lets the build rebase them
  onto the app base, and an e2e test asserts the icon resolves from a deep route
  ([#212](https://github.com/fclairamb/solidping/issues/212))
* **deps:** update module golang.org/x/crypto to v0.55.0
  ([#210](https://github.com/fclairamb/solidping/issues/210))
  ([c0dbdff](https://github.com/fclairamb/solidping/commit/c0dbdff71172c6acecfcfb5e8513d62d709af356))

## [0.12.0](https://github.com/fclairamb/solidping/compare/v0.11.0...v0.12.0) (2026-08-10)


### Features

* **telegram:** Telegram joins the alert channels, driven by an instance-owned bot. A user
  connects by following a one-time deep link that opens a chat with the bot, and escalations are
  dispatched there with per-incident threading, so a single incident stays one conversation
  rather than a stream of unrelated messages. The dashboard's notifications page hosts the
  connect and reconnect flow, and a public capability flag lets the frontend hide the channel
  entirely on an instance that has no bot configured
  ([#209](https://github.com/fclairamb/solidping/issues/209))
  ([f1dd548](https://github.com/fclairamb/solidping/commit/f1dd5483326ada48147f194703fc44aad56d98ee))
* **telegram:** a bot token is the only setting an operator has to provide. The bot's username
  and the webhook secret are derived from the token at boot and persisted, the webhook is
  re-registered on every start so a rotated secret converges on its own, and
  `SP_TELEGRAM_ENABLED` became a tri-state switch — unset means "on if a token is present",
  leaving an explicit `true`/`false` as a deliberate override
  ([#209](https://github.com/fclairamb/solidping/issues/209))
* **whatsapp:** WhatsApp alerts carry a button linking straight to the check, so a page can be
  acted on without hunting for the check in the dashboard
  ([#209](https://github.com/fclairamb/solidping/issues/209))
* **embed:** the embedded status widget links back to the status page by default, with a
  `data-link="false"` opt-out for pages that would rather not navigate away. The dashboard's
  widget card exposes it as a toggle ([#209](https://github.com/fclairamb/solidping/issues/209))
* **heartbeat:** a heartbeat ping can report how long the job it guards actually took —
  `durationMs` in the structured body is threaded into the recorded result's duration instead of
  being discarded ([#209](https://github.com/fclairamb/solidping/issues/209))
* **checks:** the checks list serves each check's last status change directly, so "how long has
  this been up" no longer has to be reconstructed from result history
  ([#209](https://github.com/fclairamb/solidping/issues/209))
* **dash0:** each row of the account Organizations list gets a direct Settings shortcut,
  replacing a switch-then-navigate detour
  ([#209](https://github.com/fclairamb/solidping/issues/209))


### Bug Fixes

* **checks:** the checks list no longer burns a CPU core. Last-result lookups descend a
  per-check index instead of sequentially scanning the results table, a live results event
  refreshes only what changed rather than refetching the whole list, and the steady-state poll
  runs every 10s as intended. Regression tests assert the absence of sequential scans and of
  temp-file spill, each with a positive control
  ([#209](https://github.com/fclairamb/solidping/issues/209))
* **api:** `getCheck` declares its `with` query parameter in the OpenAPI spec — the endpoint
  accepted it but never advertised it, so generated clients could not pass it
  ([#209](https://github.com/fclairamb/solidping/issues/209))
* **telegram:** an escalation with no severity set can page Telegram, instead of being silently
  dropped ([#209](https://github.com/fclairamb/solidping/issues/209))
* **telegram:** a connect attempt from a group chat, or with an empty chat id, is refused rather
  than producing a contact that can never be delivered to
  ([#209](https://github.com/fclairamb/solidping/issues/209))
* **telegram:** a bare `SP_TELEGRAM_ENABLED=` is read as unset rather than as an explicit "off"
  ([#209](https://github.com/fclairamb/solidping/issues/209))
* **docs:** the WhatsApp template instructions match what Meta actually accepts, and the
  placeholder code spans stay on one line so MDX can parse them
  ([#209](https://github.com/fclairamb/solidping/issues/209))
* **deps:** update go dependencies (non-major)
  ([#207](https://github.com/fclairamb/solidping/issues/207))
  ([24985eb](https://github.com/fclairamb/solidping/commit/24985eb906fb6b1ce85463ff3a56a4ee2b54cc62))

## [0.11.0](https://github.com/fclairamb/solidping/compare/v0.10.0...v0.11.0) (2026-08-09)


### ⚠ BREAKING CHANGES

* **members:** the member-management write routes
  (`POST`/`PATCH`/`DELETE /api/v1/orgs/:org/members`) are now admin-only. Any member of an
  organization — including a read-only `viewer` — could previously add members, change other
  members' roles (including promoting themselves to `admin`) and remove members; there was no
  admin check on the routes or in the handlers. Reads stay open to every member, because the
  escalation-policy editor and the member picker need them. An integration that wrote members
  with a non-admin token now receives a `403 FORBIDDEN`
  ([#204](https://github.com/fclairamb/solidping/issues/204))
* **cli:** `sp auth login` now uses the RFC 8628 device-authorization flow, replacing the
  loopback-browser flow. A host with no browser — a server, a container, an SSH session — can
  authenticate by visiting a URL elsewhere and entering a code, and the CLI no longer opens a
  local listening port to catch a redirect
  ([#204](https://github.com/fclairamb/solidping/issues/204))
* **orgs:** deleting an organization is owner-only and requires confirming the slug.
  Organization creators become `owner`, and every role gate is now hierarchy-aware, so an
  `admin` no longer inherits the ability to remove the organization or to touch an owner
  ([#204](https://github.com/fclairamb/solidping/issues/204))
* **integrations:** saving a Twilio connection now verifies the credentials against Twilio
  before persisting. A wrong Account SID or auth token — or one belonging to a different region
  than the connection declares — is rejected at configuration time with a `VALIDATION_ERROR`
  rather than failing silently at 3 a.m. on the first page
  ([#204](https://github.com/fclairamb/solidping/issues/204))

### Features

* **orgs:** an `owner` role sits above `admin`, with the privilege hierarchy enforced against
  the live membership row rather than the JWT claim. Only an owner may grant ownership, modify
  or remove another owner, or delete the organization, and the last owner cannot be removed
  ([#204](https://github.com/fclairamb/solidping/issues/204))
  ([e4c9cb7](https://github.com/fclairamb/solidping/commit/e4c9cb791c114d7da0881737bb8ea6ab4689dfa8))
* **orgs:** organizations get an editable profile — display name, uploaded logo, and a slug
  rename that keeps working. Previous slugs are stored and redirect across every org-scoped API
  group, so renaming no longer breaks dashboard links, status pages, badges or embedded widgets;
  aliases are released at the database choke points and replaced logo files are retired
  ([#204](https://github.com/fclairamb/solidping/issues/204))
* **orgs:** a user who already belongs to an organization can create another one. A new
  Organizations tab in the account section lists every org with its logo, slug and the user's
  role, marks the current one, switches between them, and hosts the create form — previously
  reachable only by hand-typing `/no-org` or calling the API
  ([#204](https://github.com/fclairamb/solidping/issues/204))
* **status pages:** a status page can now be embedded anywhere. A public summary endpoint
  exposes the server-computed rollup, an SVG badge endpoint renders it as an image, and a
  JavaScript widget served from `/embed/v1/widget.js` drops a live status block into any page —
  with `data-force-status` and `data-size` attributes, a live preview, size selection and label
  overrides in the dashboard's appearance settings
  ([#204](https://github.com/fclairamb/solidping/issues/204))
* **cli:** the device-authorization flow is backed by RFC 8628 endpoints with org-bound consent,
  persisted request storage on both database dialects, and a dashboard consent page with an org
  picker ([#204](https://github.com/fclairamb/solidping/issues/204))
* **checks:** a check can be pinned to an address family with a shared `ipVersion` option, so an
  IPv4-only or IPv6-only probe is a deliberate choice rather than whatever the resolver
  returned. Invalid, unsupported and tunneled values are rejected at write time, the dashboard
  shows which family the probe actually used, and Better Stack imports carry `ip_version` across
  with a warning about its both-families default
  ([#204](https://github.com/fclairamb/solidping/issues/204))
* **checks:** HTTP checks gain `verifySsl` and `followRedirects` options, exposed as dashboard
  toggles and mapped by the importers instead of being warned about and dropped
  ([#204](https://github.com/fclairamb/solidping/issues/204))
* **integrations:** a Twilio connection can name its region, so an account provisioned in
  Ireland (`ie1`) or Australia (`au1`) works instead of every request landing on US1 and failing
  authentication. The region is validated by format rather than an allowlist, so a region Twilio
  adds later needs no code change, and it resolves the API base on all three paths — escalation
  SMS, escalation voice, and phone-contact verification
  ([#204](https://github.com/fclairamb/solidping/issues/204))
* **auth:** federated-login and Slack organization joins go through one shared admission policy,
  so who may be admitted into an org is decided at a single chokepoint rather than per-provider.
  Slack workspace members are admitted into their linked org through it, and the Slack app
  install routes through the same gate
  ([#204](https://github.com/fclairamb/solidping/issues/204))
* **entitlements:** the billing service authenticates by signing its requests — HMAC-SHA256 over
  timestamp, method, path and body digest — with independent key sets per direction, so keys
  rotate without a lockstep restart. The legacy static bearer still works but is now gated and
  logged as deprecated ([#204](https://github.com/fclairamb/solidping/issues/204))
* **config:** `SP_NODE_ROLE` accepts a comma-separated list, so one node can run `api` and
  `jobs` without also running checks ([#204](https://github.com/fclairamb/solidping/issues/204))
* **docs:** the documentation site gets offline local search
  ([#204](https://github.com/fclairamb/solidping/issues/204))

### Bug Fixes

* **checks:** an address-family failure now reports the same status on every check type, instead
  of surfacing differently depending on which checker ran
  ([#204](https://github.com/fclairamb/solidping/issues/204))
* **orgs:** a deleted organization's internal checks are stopped along with it
  ([#204](https://github.com/fclairamb/solidping/issues/204))
* **dash0:** editing an organization's name no longer rewrites its slug. The slug is a
  load-bearing address, so moving it is now always something the user typed on purpose rather
  than a side effect of retitling ([#204](https://github.com/fclairamb/solidping/issues/204))
* **slack:** the Slack auto-join opt-out fails closed, and how to set it is documented
  ([#204](https://github.com/fclairamb/solidping/issues/204))
* **deps:** `go generate` for the API client works again — `go-yit` had drifted past the
  `yaml-jsonpath` version `oapi-codegen` requires, breaking the tool's own build
  ([#204](https://github.com/fclairamb/solidping/issues/204))
* **migrations:** the unreleased migration is named `010_v0_10_0` rather than `v0_9_0`, so a
  consolidated release-cycle migration is not silently skipped against a database that already
  recorded the older number ([#204](https://github.com/fclairamb/solidping/issues/204))

## [0.10.0](https://github.com/fclairamb/solidping/compare/v0.9.0...v0.10.0) (2026-08-08)


### Features

* **checkers:** ClickHouse health checks over the native protocol
  ([#203](https://github.com/fclairamb/solidping/issues/203))
  ([57d6f67](https://github.com/fclairamb/solidping/commit/57d6f670484827a87164810007b3960e2926cc13))


### Bug Fixes

* **deps:** update dependency motion to v13
  ([#202](https://github.com/fclairamb/solidping/issues/202))
  ([5425dcf](https://github.com/fclairamb/solidping/commit/5425dcffee6413c491d5a09ba0ff0886cb19b96f))
* **deps:** update github.com/dop251/goja digest to 493f220
  ([#200](https://github.com/fclairamb/solidping/issues/200))
  ([d029a09](https://github.com/fclairamb/solidping/commit/d029a092c129eaecb8b2a58b2278a74dfb887137))

## [0.9.0](https://github.com/fclairamb/solidping/compare/v0.8.0...v0.9.0) (2026-08-07)


### Features

* **cli:** config-as-code for checks. `sp checks export` / `import` round-trip a whole check
  catalog as YAML, `sp checks diff` shows what an import would change before it runs, and
  `sp checks validate` accepts a complete export document offline — no server, no credentials —
  so a catalog can be linted in CI ([#198](https://github.com/fclairamb/solidping/issues/198))
  ([ec971d6](https://github.com/fclairamb/solidping/commit/ec971d676c3a120b89803bfedd8f87c45ed38396))
* **config:** `SP_NODE_NAME` overrides a worker's identity instead of deriving it from
  `os.Hostname()`. Worker identity becomes a deployment decision rather than an accident of the
  container's UTS namespace, which unblocks running check workers under Kubernetes
  `hostNetwork: true` — there the pod's `spec.hostname` is ignored and the node name, dots and
  all, is rejected by the `workers.slug` constraint. It also fixes silent slug collisions: two
  workers whose hostnames shared their first 15 characters previously collapsed onto one
  `workers` row and fought over it. The check worker and the job worker now share one identity
  helper, and a truncated hostname logs a warning naming the resulting slug
  ([#198](https://github.com/fclairamb/solidping/issues/198))
* **config:** an illegal worker slug now fails fast at startup with a message naming the
  offending value and `SP_NODE_NAME`, instead of surfacing as an opaque Postgres constraint
  violation after the worker has already started and silently failed to register
  ([#198](https://github.com/fclairamb/solidping/issues/198))
* **docs:** a Tour page that shows the product in motion. A regenerable Playwright pipeline
  (`make showcase`) drives the real dashboard to produce screenshots and an AV1 screen recording
  of the create-an-HTTP-check flow, so the docs site finally shows what SolidPing looks like
  instead of only describing it. The media regenerates on demand rather than rotting as the UI
  changes ([#198](https://github.com/fclairamb/solidping/issues/198))


### Bug Fixes

* **agents:** agent private keys are never written to logs or stdout. Key material was
  previously echoed during agent bootstrap; printing it now requires opting in explicitly with
  `SP_AGENT_PRINT_KEYS`. A malformed `SP_SYSTEM_AGENT_ENROLLMENT_TOKENS` entry is no longer
  echoed into the logs either ([#198](https://github.com/fclairamb/solidping/issues/198))
* **checks:** `ValidateDocument` no longer mutates the document it was handed, so validating an
  export could no longer alter it before import
  ([#198](https://github.com/fclairamb/solidping/issues/198))
* **e2e:** end-to-end specs no longer silently test the wrong server. Specs across the dashboard
  and the public status page read a dead `E2E_API_BASE` variable or a hardcoded
  `localhost:4000`, so they hit the local dev loop regardless of `E2E_BASE_URL` — a suite
  pointed at a test server was quietly validating something else entirely. Both suites now
  derive their origin from a shared fixtures module, with a lint guard in each config so it
  cannot regress ([#198](https://github.com/fclairamb/solidping/issues/198))
* **e2e:** session-sensitive tests get a dedicated login instead of mutating the shared worker
  session, removing a source of cross-test flakiness
  ([#198](https://github.com/fclairamb/solidping/issues/198))
* **e2e:** the `kubernetes-cluster` spec cleans up after itself when an assertion fails, instead
  of leaking state into later tests ([#198](https://github.com/fclairamb/solidping/issues/198))

## [0.8.0](https://github.com/fclairamb/solidping/compare/v0.7.1...v0.8.0) (2026-08-05)


### Features

* **status pages:** per-page availability colour thresholds. Each status page can now set its
  own green/amber floors instead of everything being judged against a hardcoded 99.9/99.0, via a
  new typed `settings` JSONB column on `status_pages`. The public payload always exposes the
  resolved effective values, so consumers never need to know the defaults. Badges deliberately
  stay on the global defaults — they are check-scoped and have no page context
  ([#196](https://github.com/fclairamb/solidping/issues/196))
* **status pages:** small-bucket availability calibration. A bucket with exactly one failed
  sample now renders at worst amber, never red; red requires at least two failures. This fixes
  the cliff where a single failed minute painted a whole hour red on 1-minute checks, so bar
  harshness reflects incident severity rather than check frequency
  ([#196](https://github.com/fclairamb/solidping/issues/196))
* **dash0:** list-page search boxes sync to the URL as `?q=`. Filtered views on checks, status
  updates, status pages, maintenance windows, integrations, escalation policies and dependencies
  are now shareable and bookmarkable, and survive a reload or back-navigation
  ([#196](https://github.com/fclairamb/solidping/issues/196))
* **agents:** fleet-wide Agents view on the server page, backed by a new superadmin
  `GET /api/v1/system/agents`. Platform-operated `kind='system'` agents belong to no
  organization and were previously listed nowhere — visible only by querying the database by
  hand. Includes a staleness cue for agents unheard-from for more than five minutes, since the
  GC only retires them after seven days
  ([#196](https://github.com/fclairamb/solidping/issues/196))
* **slugs:** entity slug maximum raised from 20/40/50 to 100 characters, consistently across
  checks, check groups, status pages and severities. Long descriptive names are no longer
  rejected or silently truncated. Organization slugs (a URL path segment and JWT claim) and
  private region slugs are deliberately unchanged
  ([#196](https://github.com/fclairamb/solidping/issues/196))


### Bug Fixes

* **checkers:** retry transient DNS failures instead of burning the whole check budget
  ([#194](https://github.com/fclairamb/solidping/issues/194))
  ([deda12e](https://github.com/fclairamb/solidping/commit/deda12e480e1f0ccab08793afa6b79136912827d))
* **db:** widen the slug length CHECK constraints that shadowed the application-level limit.
  Both dialects capped slugs at 40/50 characters in the database, so a longer slug passed
  validation and then failed at write time
  ([#196](https://github.com/fclairamb/solidping/issues/196))
* **dash0:** stop the new `?q=` write-back from looping on a logged-out deep link, which nested
  `returnTo` one level deeper on each pass until the renderer hung
  ([#196](https://github.com/fclairamb/solidping/issues/196))


### Miscellaneous Chores

* **fly:** deployment config for the Tokyo (`jp-1`) platform check agent, with identity pinned
  via `SP_AGENT_KEYS` so the agent row stays stable across deploys
  ([#196](https://github.com/fclairamb/solidping/issues/196))

## [0.7.1](https://github.com/fclairamb/solidping/compare/v0.7.0...v0.7.1) (2026-08-04)


### Bug Fixes

* **deps:** Go dependencies rolled forward — koanf (`v2`, and the json/yaml/env/structs
  providers), `docker/go-connections` v0.8.1, `go.uber.org/zap` v1.28.0, and the OTel OTLP
  trace/metric exporters v1.45.0. The OTel **log** signal (`otel/log`, `otel/sdk/log`, and the
  two `otlplog` exporters) is deliberately held at 0.20.x: `contrib/bridges/otelslog` is only
  released up to v0.19.0, which is built against the v0.20.0 API, so advancing the log modules
  alone breaks the build (`undefined: log.Value` / `log.KeyValue`). A Renovate rule pins them
  until the bridge catches up. ([#190](https://github.com/fclairamb/solidping/issues/190))
  ([e090f93](https://github.com/fclairamb/solidping/commit/e090f93d04313553e1150ea5d2e0d2973639e77e))

## [0.7.0](https://github.com/fclairamb/solidping/compare/v0.6.2...v0.7.0) (2026-08-04)

Two batches landed in this release: [#170](https://github.com/fclairamb/solidping/issues/170) (`1184b15`) and [#175](https://github.com/fclairamb/solidping/issues/175) (`9ffd436`). The headline is that a status page can now live on your own domain over HTTPS with no external proxy and no second DNS record, checks can be read as hosts rather than as a flat list, and alerting reaches phones — SMS, voice, and WhatsApp.

### Features

#### Status pages

* **custom domains + TLS:** custom domains are now single-CNAME with automatic HTTPS —
  mode-aware verification (`shared`/`token`), a new DB-backed `tls_storage` layer (migration
  `009_v0_8_0`), and an in-server ACME edge (`certmagic`, Let's Encrypt, on-demand gate on
  `:80`/`:443`) that issues, persists and reuses certificates without an external TLS proxy;
  dash0 shows a certificate-status chip on the custom-domain field. The external-proxy path is
  kept as an alternative rather than removed.
  ([#170](https://github.com/fclairamb/solidping/issues/170))
  ([1184b15](https://github.com/fclairamb/solidping/commit/1184b156c27192e2a67f9cc9842b446116e2d9e3)),
  ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))
* **appearance (custom CSS):** status pages can now be visually customized — a new dash0 route
  (`/orgs/:org/status-pages/:uid/appearance`) pairs a monospace CSS editor with a live preview
  `iframe` that renders through the actual production status0 page, updated via a
  300ms-debounced, origin-checked `postMessage` (no server round-trip). `customCss` is exposed
  end-to-end (DB column, storage services, API DTOs, CLI `--custom-css`/`--custom-css-file`, MCP
  tools), capped at 64 KB with `@import` rejected (external `url()` stays allowed), and rendered
  on the public page as a React text child so a stray `</style>` can't break out. Documented
  with the full CSS variables theming API (`--brand`, `--background`, `--foreground`, status
  colors, `.dark`, …) and covered by Playwright E2E.
  ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))
* **appearance (theming hooks):** custom CSS can now retarget the page logo and the version
  string, which previously had no stable hook to style against.
  ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))
* **group resources:** a status page can publish a check *group* as a single resource, so a host
  monitored by several checks reads as one line to subscribers instead of leaking your internal
  monitoring topology. ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))

#### Checks, groups, and hosts

* **check groups (status rollup):** groups now carry an aggregated status, so a host monitored
  by several checks can be read as one unit rather than as N independent signals.
  ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))
* **checks list (collapsed groups):** grouped checks collapse into a single status row — one
  dead host no longer reads as four unrelated failures.
  ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))
* **checks by host:** a new view organizes checks by the host they probe, matching the way
  failures actually correlate in practice.
  ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))
* **check groups (slug):** the group slug is now editable from the dashboard, so DevOps scripts
  that address groups by slug are no longer stuck with whatever the group was first called.
  ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))
* **heartbeat checks:** the heartbeat token can now be viewed and regenerated from the check
  page, instead of being visible only at creation.
  ([#170](https://github.com/fclairamb/solidping/issues/170))
  ([1184b15](https://github.com/fclairamb/solidping/commit/1184b156c27192e2a67f9cc9842b446116e2d9e3))
* **importers:** import existing checks from **Gatus**, **Better Stack**, and **Uptime Kuma**,
  so moving to SolidPing doesn't mean re-entering a monitoring estate by hand.
  ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))

#### Alerting and integrations

* **SMS / voice:** new alert channels that can actually wake someone up — SMS and voice call,
  alongside the existing chat and email destinations.
  ([#170](https://github.com/fclairamb/solidping/issues/170))
  ([1184b15](https://github.com/fclairamb/solidping/commit/1184b156c27192e2a67f9cc9842b446116e2d9e3))
* **WhatsApp:** a WhatsApp alert channel driven directly through Meta's Cloud API — no BSP in
  the middle. Monthly send volume is metered and surfaced on the org Usage page.
  ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))
* **Microsoft Teams:** a Teams notification integration, plus a Slack-grade **Teams bot** with
  two-way interaction rather than one-way webhook posts.
  ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))
* **escalation policies:** the user picker now shows each user's email next to their name, so
  same-named users are distinguishable when building a rotation.
  ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))

#### Private locations

* **system agents (fly.io):** cloud/platform workers are generalized into platform-operated
  "system agents" alongside the existing customer-managed deported agents. Enrollment tokens for
  platform agents are reconciled declaratively from `SP_SYSTEM_AGENT_ENROLLMENT_TOKENS` (not
  mintable through the org-admin routes — dropping the fly secret is the revocation path), a new
  self-rescheduling `agent_gc` job retires silent `kind=system` agents after a configurable
  window (default 7 days) and prunes consumed reconnect nonces, and server-side EWMA cost/delay
  accounting is now persisted for results submitted over the agent transport, matching the
  in-process worker's behavior. Adds a fly.io deploy reference (`deploy/fly/`) and an ops
  runbook. ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))

#### Platform

* **analytics:** PostHog is now wired into both the backend and the dashboard, so product usage
  is measurable instead of guessed at.
  ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))
* **docs:** `llms.txt` and `llms-full.txt` are served at the conventional root path
  (`/llms.txt`), not just under `/docs`, so crawlers find them where they expect (GitHub issue
  [#183](https://github.com/fclairamb/solidping/issues/183)).
  ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))
* **entitlements:** `maxCustomDomains` was enforced but invisible — it now appears on the org
  Usage page and in the wiki, and a cap of `0` renders as a real saturated `0 / 0` row rather
  than falling through to "Unlimited".
  ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))

### Bug Fixes

* **dashboard (check stats):** the dashboard's check counters were wrong for any org with more
  than 100 checks — they counted the first page rather than the org. Backed by a new cached
  stats API (GitHub issue [#172](https://github.com/fclairamb/solidping/issues/172)).
  ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))
* **dashboard (active incidents):** the same class of bug on the incident counter — the "Active
  incidents" KPI capped at the requested page size (5) because the incidents list endpoint
  returned no total. The endpoint now returns `pagination.total`, computed from the same filter
  as the list so the count can't drift from it, and the tile reads the total.
  ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))
* **custom domains (TLS storage, Postgres):** prefix-based lookups in the Postgres TLS store
  (`TLSStorageList`, and the prefix branch of `TLSStorageDelete`) used a half-open key range
  (`key >= 'certificates/' AND key < 'certificates0'`) that only matches under the `C` collation
  — every common non-C collation (including glibc `en_US.utf8`, the default on the official
  postgres image and most distro installs) primary-ignores `/`, so the range silently matched
  nothing. On an affected database this meant `customDomainCertStatus` stayed `"none"` forever
  even after a successful ACME issuance, and a prefix delete could leave certificate private
  keys behind undeleted. Fixed by switching to a collation-independent
  `LIKE 'prefix%' ESCAPE '\'` match (the SQLite store is unaffected and intentionally keeps its
  range comparison — see its code comment).
  ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))
* **integrations (Google Chat / Mattermost):** the senders read `webhookUrl` while the dashboard
  saved `webhook_url`, so a webhook configured through the UI never fired.
  ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))
* **checks list (filtering):** empty check groups are hidden while a search or filter is active,
  instead of leaving a wall of empty group headers behind (GitHub issue
  [#171](https://github.com/fclairamb/solidping/issues/171)).
  ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))
* **results (compaction):** aggregation was not transactional — a window of raw rows could
  survive compaction, leaving duplicated data behind.
  ([#170](https://github.com/fclairamb/solidping/issues/170))
  ([1184b15](https://github.com/fclairamb/solidping/commit/1184b156c27192e2a67f9cc9842b446116e2d9e3))
* **results (storage):** tier-1 storage trim — dead columns and duplicated payloads dropped from
  the results table. ([#170](https://github.com/fclairamb/solidping/issues/170))
  ([1184b15](https://github.com/fclairamb/solidping/commit/1184b156c27192e2a67f9cc9842b446116e2d9e3))
* **status0:** a regression guard for the recurring `removeChild` crash, which had no E2E
  coverage until now. ([#175](https://github.com/fclairamb/solidping/issues/175))
  ([9ffd436](https://github.com/fclairamb/solidping/commit/9ffd436a4e40f5968439a425824c0525784851d8))
* **deps:** Go dependencies rolled forward
  ([#167](https://github.com/fclairamb/solidping/issues/167),
  [#178](https://github.com/fclairamb/solidping/issues/178),
  [#184](https://github.com/fclairamb/solidping/issues/184),
  [#189](https://github.com/fclairamb/solidping/issues/189)), `dop251/goja`
  ([#159](https://github.com/fclairamb/solidping/issues/159),
  [#169](https://github.com/fclairamb/solidping/issues/169)), `prometheus/common` to v0.70.1
  ([#168](https://github.com/fclairamb/solidping/issues/168)), `sijms/go-ora` to v3
  ([#186](https://github.com/fclairamb/solidping/issues/186),
  [#187](https://github.com/fclairamb/solidping/issues/187)), `vanng822/go-premailer` to v1.35.0
  ([#188](https://github.com/fclairamb/solidping/issues/188)), and recharts to v3.10.1
  ([#177](https://github.com/fclairamb/solidping/issues/177)).

## [0.6.2](https://github.com/fclairamb/solidping/compare/v0.6.1...v0.6.2) (2026-07-21)


### Bug Fixes

* **checks (DNS):** the check form had no way to assert on what a DNS lookup actually resolved
  to — it could only confirm the lookup succeeded. A record, AAAA record, and every other
  supported record type (CNAME, MX, NS, TXT) now expose an "Expected" field: A/AAAA use a chip
  input (validated as IPv4/IPv6 respectively, invalid entries block save) since a lookup can
  return multiple IPs, while the others use a one-value-per-line textarea (TXT values may
  contain spaces, which a chip input would incorrectly split on) matched exactly against the
  resolved records. The check fails unless every listed value is present; leaving the field
  empty keeps today's behavior of only requiring a successful resolution. Switching record type
  always writes only the matching config key, never both (the backend rejects a config carrying
  both `expected_ips` and `expected_values`).
  ([#161](https://github.com/fclairamb/solidping/issues/161))
  ([d91e60b](https://github.com/fclairamb/solidping/commit/d91e60b60b452d38ba84326e680e932b25bbacec))

## [0.6.1](https://github.com/fclairamb/solidping/compare/v0.6.0...v0.6.1) (2026-07-21)


### Bug Fixes

* **checks (HTTP):** the expected-status field only ever accepted a single numeric code, even
  though the backend has long supported a list of exact codes and `NXX` wildcards (`4XX`, `5XX`,
  …) — the UI just never exposed it. The HTTP check form now uses a chip input: type or paste
  `200 201 4XX` (space/comma/semicolon/Enter-separated) to get one removable chip per code,
  invalid patterns render as a destructive chip and block save, and a plain `200`-only check
  keeps saving with neither status key (today's implicit-default behavior, unchanged). Existing
  checks using the deprecated single `expectedStatus` field keep working and migrate to the list
  on next save. The chip input itself is a new reusable `TokenChipsInput` shared with (and
  replacing the bespoke implementation behind) the email-integration recipients field, and is
  documented in the dashboard's design reference.
  ([#158](https://github.com/fclairamb/solidping/issues/158))
  ([85f6d41](https://github.com/fclairamb/solidping/commit/85f6d41f90f8b9a85ef01bcdafad531e00596215))

## [0.6.0](https://github.com/fclairamb/solidping/compare/v0.5.0...v0.6.0) (2026-07-21)


### Features

* **checks (multi-region):** selecting several regions no longer divides the check frequency
  between them — the configured period now applies **per region**. A 1-minute check on 3 regions
  runs every minute *in each region* (previously every 3 minutes per region), with executions
  staggered evenly across the period by default (e.g. +0s / +20s / +40s). A new optional
  **`regionSpread`** override — a first-class field on the check, exposed as a "Region spread"
  control on the check form (shown with 2+ regions, all locales) — forces a custom inter-region
  offset (e.g. `1s` for near-simultaneous sampling to compare cross-region latency); validated
  `0 ≤ spread < period`, empty reverts to automatic spreading. Existing multi-region checks are
  migrated by an idempotent startup reconcile (migration `007_v0_6_0`, `checks.region_spread`).
  (**behavior change**: a multi-region check now actually executes `regions ×` more often and
  its checks-per-minute consumption is counted as `regions × 60s / period` — the check form and
  the org Usage page both say so.) ([#156](https://github.com/fclairamb/solidping/issues/156))
  ([a08bfd8](https://github.com/fclairamb/solidping/commit/a08bfd8ff56c7449a206e62f0613c874a3a5372b))
* **check groups:** groups are now manageable end-to-end from the dashboard — a group edit page
  with an **escalation policy** picker (and a policy indicator on the groups list), direct
  edit/delete row actions replacing the old overflow menu, delete from the edit page, and a
  breadcrumb back to the checks index.
  ([#156](https://github.com/fclairamb/solidping/issues/156))
  ([a08bfd8](https://github.com/fclairamb/solidping/commit/a08bfd8ff56c7449a206e62f0613c874a3a5372b))
* **checks (list API):** opt-in **`sort=group`** on `GET /checks` orders results by check group
  with a composite keyset cursor, so the grouped checks index paginates correctly instead of
  slicing groups apart across pages; default ordering is unchanged and unknown `sort` values are
  rejected. ([#156](https://github.com/fclairamb/solidping/issues/156))
  ([a08bfd8](https://github.com/fclairamb/solidping/commit/a08bfd8ff56c7449a206e62f0613c874a3a5372b))
* **private locations (deported agents):** a new **`maxDeportedAgents`** entitlement caps how
  many agents an org can enroll — enforced at both enrollment-token mint and agent enrollment —
  with agent usage shown on the org Usage page and a SaaS plan-gate ladder documented.
  ([#156](https://github.com/fclairamb/solidping/issues/156))
  ([a08bfd8](https://github.com/fclairamb/solidping/commit/a08bfd8ff56c7449a206e62f0613c874a3a5372b))
* **server (internal):** the HTTP router migrated from the archived `uptrace/bunrouter` to
  **`go-chi/chi`** behind an in-repo `httpx` adapter that keeps error-returning handlers and the
  middleware-group ergonomics; route-matching precedence is covered by table-driven parity
  tests. ([#156](https://github.com/fclairamb/solidping/issues/156))
  ([a08bfd8](https://github.com/fclairamb/solidping/commit/a08bfd8ff56c7449a206e62f0613c874a3a5372b))


### Bug Fixes

* **checks (sub-minute):** a sub-minute check could sit idle past its tick when every worker was
  parked on the long-poll — the fetcher now wakes on a next-eligible-job hint instead of waiting
  out the full poll interval, on both in-process workers and deported agents.
  ([#156](https://github.com/fclairamb/solidping/issues/156))
  ([a08bfd8](https://github.com/fclairamb/solidping/commit/a08bfd8ff56c7449a206e62f0613c874a3a5372b))
* **dash0 (check groups):** the checks index no longer flashes a false "no checks" empty state
  for a group whose checks live on a later page.
  ([#156](https://github.com/fclairamb/solidping/issues/156))
  ([a08bfd8](https://github.com/fclairamb/solidping/commit/a08bfd8ff56c7449a206e62f0613c874a3a5372b))
* **dash0 (dialogs):** long unbreakable strings (e.g. enrollment tokens) no longer blow the
  dialog grid out past the viewport; an E2E guard pins the containment.
  ([#156](https://github.com/fclairamb/solidping/issues/156))
  ([a08bfd8](https://github.com/fclairamb/solidping/commit/a08bfd8ff56c7449a206e62f0613c874a3a5372b))
* **deps:** update dependency recharts to v3.10.0
  ([#155](https://github.com/fclairamb/solidping/issues/155))
  ([6c855f4](https://github.com/fclairamb/solidping/commit/6c855f4250f9c164f88735dbadbaa4fe9c0430a0))
* **deps:** update github.com/dop251/goja digest to 0fc1d42
  ([#150](https://github.com/fclairamb/solidping/issues/150))
  ([05b578c](https://github.com/fclairamb/solidping/commit/05b578c4a46404246e60de8b25c7e6c4c9f49583))
* **deps:** update go dependencies (non-major)
  ([#154](https://github.com/fclairamb/solidping/issues/154))
  ([03ce71c](https://github.com/fclairamb/solidping/commit/03ce71c4983464b65ab81b588579d0fc3be834dc))

## [0.5.0](https://github.com/fclairamb/solidping/compare/v0.4.1...v0.5.0) (2026-07-19)


### Features

* **private locations (deported agents):** monitor infrastructure that has no inbound access at
  all, by running a SolidPing agent inside your own network. Enroll it with a single-use `spe_`
  token (stored hash-only) and it generates its own keys and connects **outbound-only** over a
  WebSocket (`GET /api/v1/agent/ws`), authenticating reconnects with an Ed25519 signature over
  `method|path|timestamp|nonce` (±5min skew, nonce replay cache) — no usable agent credential is
  ever stored server-side, only public keys. Checks are pinned to a customer-defined **private
  region**, namespaced `@<org>/<region>` and matched on exact equality only, so a cloud worker
  can never prefix-match its way into a private job. A check that targets private regions only
  has its credentials **sealed to that region's agents** (`filippo.io/age` X25519
  multi-recipient, in a v2 envelope alongside the existing v1 symmetric one), so the server
  provably cannot open them. Adds an org **Private locations** page, region CRUD +
  enrollment-token mint/list/cancel + agent list/revoke, agent mode via `SP_NODE_ROLE=agent`
  (`SP_AGENT_SERVER_URL`, `SP_AGENT_ENROLLMENT_TOKEN`, `SP_AGENT_KEYS_FILE`, `SP_AGENT_KEYS`,
  `SP_AGENT_NAME`), and migration `006_v0_5_0` (`agents`, `agent_enrollment_tokens`,
  `checks.config_sealed`, `check_jobs.config_sealed`). (**breaking**: the unused HTTP
  edge-worker API — `/api/v1/workers/{register,heartbeat,claim-jobs,submit-result}` — plaintext
  `spw_` worker tokens, and the `workers.token` column are **removed**; in-process workers and
  heartbeats are unaffected) ([#145](https://github.com/fclairamb/solidping/issues/145))
  ([994bc85](https://github.com/fclairamb/solidping/commit/994bc851a887365cb57bd5018a5234f47e2717ac))
* **private locations (deported agents):** registering an agent is now a guided, step-by-step
  wizard (pick or create the private region, mint the enrollment token, copy-paste-ready
  `docker run` / `docker compose` / Kubernetes snippets with the server URL and token already
  filled in, then a live "waiting for connection" step that reports the new agent by name)
  instead of a bare token dropped on the page with no instructions; the enrollment-token list
  also now keeps a consumed token visible for an hour after use (with who used it), so the
  wizard's own success check can't lose the token it's watching to a race with the list dropping
  it. ([#145](https://github.com/fclairamb/solidping/issues/145))
  ([994bc85](https://github.com/fclairamb/solidping/commit/994bc851a887365cb57bd5018a5234f47e2717ac))
* **checks (SSH tunnels):** now works for **18 check types** (was `http`/`tcp` only) — databases
  (`postgres`, `mysql`, `mssql`, `oracle`), message brokers/queues (`redis`, `mongodb`,
  `rabbitmq`, `kafka`), and more (`smtp`, `imap`, `pop3`, `ssl`, `grpc`, `websocket`, `ftp`,
  `mqtt`) can all probe through a bastion; UDP/ICMP-based types stay untunneled since SSH only
  forwards TCP. HTTP and TCP checks reach services only available through a bastion by dialing
  through an existing SSH check's connection — set `tunnelCheckUid`, or pick the bastion in the
  tunnel selector on the check form. Hostnames are resolved **on the far side** of the tunnel,
  so private DNS names work. Tunnel setup is measured as its own `tunnel_setup_ms` metric and
  deliberately **excluded from the check's reported latency**, and a tunnel failure is
  classified distinctly from the target being down. The selector is driven by server-declared
  `supportsTunnel` capability metadata rather than a hard-coded list. A bastion **must** have
  `expected_fingerprint` set to be usable as a tunnel — an unverified bastion is a silent MITM
  on everything it carries, so this is refused rather than warned about — tunnels cannot be
  chained, and deleting a check that others tunnel through is refused with `409`. The SSH/SFTP
  check form now exposes the private-key and host-key-fingerprint fields directly (previously
  the only way to make a bastion tunnel-eligible was via the API). Tunnels also now work when
  the dependent check is dispatched to a **deported agent**: the bastion's sealed credentials
  ship to the agent verbatim — never re-encrypted, never exposed to the server on this path —
  and the agent resolves the tunnel itself; the referenced SSH check must be allocated to every
  private region the dependent runs in, and a cloud-region dependent's bastion may not be
  sealed-only. ([#145](https://github.com/fclairamb/solidping/issues/145))
  ([994bc85](https://github.com/fclairamb/solidping/commit/994bc851a887365cb57bd5018a5234f47e2717ac))
* **checks (SSH tunnels):** the empty-state selector now deep-links straight to a preselected
  SSH check form instead of dropping you on the plain checks list and losing your place; the
  disabled-option copy names the missing field ("needs a host key fingerprint") instead of the
  raw config key; the checks list shows a muted icon with a "via `<bastion>`" tooltip on
  tunneled checks. ([#145](https://github.com/fclairamb/solidping/issues/145))
  ([994bc85](https://github.com/fclairamb/solidping/commit/994bc851a887365cb57bd5018a5234f47e2717ac))
* **incidents:** incidents can now carry a discussion — comment from the incident page in the
  dashboard, or reply in the Slack thread SolidPing posted for the incident and it's ingested
  back as a comment (reverse thread lookup), with retry-safe dedupe so a flaky Slack API call
  can't double-post the same comment.
  ([#145](https://github.com/fclairamb/solidping/issues/145))
  ([994bc85](https://github.com/fclairamb/solidping/commit/994bc851a887365cb57bd5018a5234f47e2717ac))
* **auth:** OAuth/MCP clients (and the `sp` CLI) can now revoke their own grant once their work
  is done, instead of it lingering until TTL — a standards-compliant RFC 7009
  `POST /api/v1/oauth/revoke` endpoint (advertised via `revocation_endpoint`), a bearer-only
  `DELETE /api/v1/auth/tokens/current` for a client that no longer holds its refresh token,
  `GET /api/v1/tokens` now marks which grant is "yours" (`isCurrent`), and `sp auth logout`
  revokes server-side before clearing local credentials.
  ([#145](https://github.com/fclairamb/solidping/issues/145))
  ([994bc85](https://github.com/fclairamb/solidping/commit/994bc851a887365cb57bd5018a5234f47e2717ac))
* **server:** unrecognized `SP_*` environment variables now log a startup warning, so a typo'd
  or stale env var in a deploy is no longer silently ignored.
  ([#145](https://github.com/fclairamb/solidping/issues/145))
  ([994bc85](https://github.com/fclairamb/solidping/commit/994bc851a887365cb57bd5018a5234f47e2717ac))
* **escalation:** organization default escalation policy plus an incident assignment picker,
  alongside a consolidation of the migration set.
  ([#148](https://github.com/fclairamb/solidping/issues/148))
  ([bb585a8](https://github.com/fclairamb/solidping/commit/bb585a8e3db6e6ab51cd7ed4e88ad770c6cce71c))


### Bug Fixes

* **checks / integrations (secrets):** ⚠️ fixed an active credential leak — with
  `SP_ENCRYPTION_MASTER_KEY` unset, `GET`/`LIST` responses on checks and integration connections
  returned secrets (SSH private keys, HTTP basic-auth passwords, connection tokens) **in
  plaintext to any org member, including `viewer`s**. Secret/public config separation is now
  unconditional in every storage mode: a new plaintext envelope replaces the old behavior of
  merging secrets back into the public config when no master key is configured, pre-existing
  rows with secrets sitting in the public column are migrated on startup, and API responses
  redact any type-declared secret field as defense-in-depth regardless of storage mode. **If you
  have run with encryption disabled, rotate any check or integration credentials configured
  before upgrading.** ([#145](https://github.com/fclairamb/solidping/issues/145))
  ([994bc85](https://github.com/fclairamb/solidping/commit/994bc851a887365cb57bd5018a5234f47e2717ac))
* **checks (encryption):** with `SP_ENCRYPTION_MASTER_KEY` set, **encrypted checks ran without
  their secrets**. The in-process worker only ever read the public half of the config, so HTTP
  passwords, SSH private keys and database passwords were silently stripped before execution —
  the check then ran, and failed or misreported, as if the credential had never been configured.
  Secrets are now decrypted and merged at the claim boundary, and a job whose envelope cannot be
  opened is **never dispatched credential-less and never silently skipped**: it is dropped from
  the batch and reported as an explicit error result naming the fix, which also releases its
  lease so the check goes visibly red instead of stalling.
  ([#145](https://github.com/fclairamb/solidping/issues/145))
  ([994bc85](https://github.com/fclairamb/solidping/commit/994bc851a887365cb57bd5018a5234f47e2717ac))
* **checks (logging):** secret config values are no longer written to the per-execution
  `Executing check job` log line, which printed the check's config verbatim at INFO level. This
  also affected **deployments with encryption disabled**, where secrets live in the public
  config by design and were already being logged in the clear. Values whose keys the check type
  declares secret are now replaced with `<redacted>` (keys are kept, so the line stays
  debuggable), and a check type that cannot be resolved has every value redacted rather than
  none. ([#145](https://github.com/fclairamb/solidping/issues/145))
  ([994bc85](https://github.com/fclairamb/solidping/commit/994bc851a887365cb57bd5018a5234f47e2717ac))
* **checks (HTTP):** basic-auth credentials are no longer stored in cleartext — username and
  password are folded into a single encrypted `basicAuth` config key. Editing an HTTP check no
  longer silently wipes its stored secret headers. (**breaking** for API consumers reading
  `config.username` / `config.password` directly: both leave the public config once a check is
  re-saved. Existing rows keep working until then — lazy migration, no backfill.)
  ([#145](https://github.com/fclairamb/solidping/issues/145))
  ([994bc85](https://github.com/fclairamb/solidping/commit/994bc851a887365cb57bd5018a5234f47e2717ac))
* **incidents:** an incident could **auto-resolve on its first success**, ignoring the
  configured recovery period, because the recovery clock was shared across consecutive incidents
  and still carried the previous incident's timestamp. It is now scoped to the incident it
  resolves. ([#145](https://github.com/fclairamb/solidping/issues/145))
  ([994bc85](https://github.com/fclairamb/solidping/commit/994bc851a887365cb57bd5018a5234f47e2717ac))
* **rate limiting:** the default per-client HTTP limits were low enough that **normal dashboard
  use produced 429s** — on an org with live checks, one checks-page tab refetches every
  check-group panel on each realtime tick (~200 req/min for 10 groups), eating most of the old
  `300/min` budget, so a reload or a second tab tripped the limit. Defaults are now sized
  against that measured profile: `requests_per_minute` 300 → **1800**, `burst` 60 → **360**,
  `rate_queue` 10 → **60**, `concurrency_queue` 10 → **40** (`max_concurrent` stays at 20 — a
  page-load burst of parallel fetches now parks briefly in the deeper waiting room instead of
  429ing; deployments that set `SP_SERVER_RATE_LIMITING_*` explicitly are unaffected).
  ([#145](https://github.com/fclairamb/solidping/issues/145))
  ([994bc85](https://github.com/fclairamb/solidping/commit/994bc851a887365cb57bd5018a5234f47e2717ac))
* **dash0 (checks):** the checks list page issued one request per check group on every realtime
  tick, which is what drove the rate-limit pressure above in the first place; it's now batched
  into a single query grouped client-side, and the query retry policy honors a `429` response's
  `Retry-After` header instead of a fixed backoff.
  ([#145](https://github.com/fclairamb/solidping/issues/145))
  ([994bc85](https://github.com/fclairamb/solidping/commit/994bc851a887365cb57bd5018a5234f47e2717ac))
* **private locations (deported agents):** a deported agent that lost its connection to the
  server gave no indication in its own logs and only reconnected lazily, on the next
  claim/submit — so a silent network drop could leave express dispatch dead until the next poll,
  and an in-flight request could block for the full 30s timeout even though the connection was
  already gone. The agent now logs disconnects, proactively reconnects with exponential backoff,
  pings its own connection for liveness (catching a "half-open" drop within seconds instead of
  an OS-level TCP timeout), and fails in-flight requests immediately when the connection drops
  instead of waiting out the full timeout.
  ([#145](https://github.com/fclairamb/solidping/issues/145))
  ([994bc85](https://github.com/fclairamb/solidping/commit/994bc851a887365cb57bd5018a5234f47e2717ac))
* **dash0 (realtime):** the live-updates WebSocket authenticated only via the shared
  `access_token` cookie, which another app on the same host can shadow (browsers ignore ports
  when scoping cookies) — causing the socket to `401` forever and reconnect-loop while the rest
  of the dashboard kept working normally over REST. It now authenticates the same way REST does,
  via a bearer token carried as a WebSocket subprotocol (browsers can't set an `Authorization`
  header on the handshake), with the cookie kept only as a fallback.
  ([#145](https://github.com/fclairamb/solidping/issues/145))
  ([994bc85](https://github.com/fclairamb/solidping/commit/994bc851a887365cb57bd5018a5234f47e2717ac))
* **checks (SSH tunnels):** with `SP_ENCRYPTION_MASTER_KEY` unset, every check tunneled through
  an SSH bastion **failed on every execution**
  (`cannot decrypt the ssh check credentials... (encryption disabled)`), even though the
  referenced SSH check itself ran fine — fallout from the credential-separation fix above:
  secrets now always live in a plaintext envelope when no master key is configured, but the SSH
  tunnel resolver and the Freebox LAN-lookup channel resolver still gated on `Enabled()` before
  ever trying to open it. Both now open a plaintext envelope first and only fall back to the
  key-requiring error for envelopes that actually need a key, matching how the rest of the
  codebase (job-secret merge, API loaders) already handles this.
  ([#149](https://github.com/fclairamb/solidping/issues/149))
  ([4223bdb](https://github.com/fclairamb/solidping/commit/4223bdb4110614453f15c87db6d945cb3f22c765))

## [0.4.1](https://github.com/fclairamb/solidping/compare/v0.4.0...v0.4.1) (2026-07-15)


### Bug Fixes

* **realtime:** enforce org authorization on all REST `/orgs/:org` routes and unify it with the
  WebSocket check, so cross-org navigation auto-switches org instead of leaking access or
  breaking the live connection ([#138](https://github.com/fclairamb/solidping/issues/138))
  ([aa1ff56](https://github.com/fclairamb/solidping/commit/aa1ff5617c533aa2d438b04cf8f40b0894b69b4d))
* **heartbeats:** accept an `Authorization: Bearer` token plus a structured JSON body, rendered
  as its own result-detail card in dash0
  ([#138](https://github.com/fclairamb/solidping/issues/138))
  ([aa1ff56](https://github.com/fclairamb/solidping/commit/aa1ff5617c533aa2d438b04cf8f40b0894b69b4d))
* **entitlements:** rename the seat-cap limit `maxSsoUsers` → `maxUsers` (provider-neutral),
  enforced at invitation acceptance (**breaking**: SaaS billing integrations reading
  `maxSsoUsers` must switch to `maxUsers`)
  ([#138](https://github.com/fclairamb/solidping/issues/138))
  ([aa1ff56](https://github.com/fclairamb/solidping/commit/aa1ff5617c533aa2d438b04cf8f40b0894b69b4d))
* **auth:** fix a flaky wall-clock assertion in the local-password-vs-LDAP-priority login test
  ([#138](https://github.com/fclairamb/solidping/issues/138))
  ([aa1ff56](https://github.com/fclairamb/solidping/commit/aa1ff5617c533aa2d438b04cf8f40b0894b69b4d))
* **embedded db:** change the embedded-PostgreSQL default port `5434` → `5433` (**breaking** for
  local setups pinned to the old default port)
  ([#138](https://github.com/fclairamb/solidping/issues/138))
  ([aa1ff56](https://github.com/fclairamb/solidping/commit/aa1ff5617c533aa2d438b04cf8f40b0894b69b4d))
* **deps:** update docusaurus monorepo to v3.10.2
  ([#135](https://github.com/fclairamb/solidping/issues/135))
  ([527e211](https://github.com/fclairamb/solidping/commit/527e21135a972567925e7956efa6678388331dce))
* **deps:** update github.com/go-asn1-ber/asn1-ber digest to e7dc790
  ([#133](https://github.com/fclairamb/solidping/issues/133))
  ([8bca879](https://github.com/fclairamb/solidping/commit/8bca87987ada0c87af4f1e4838c55f8a1a529fad))
* **deps:** update go dependencies (non-major)
  ([#136](https://github.com/fclairamb/solidping/issues/136))
  ([0f8dfc1](https://github.com/fclairamb/solidping/commit/0f8dfc1fe02647e2bfe4c1ff967205e775d4bdf5))

## [0.4.0](https://github.com/fclairamb/solidping/compare/v0.3.0...v0.4.0) (2026-07-14)


### Features

* **dash0 (checks):** drag-to-select **X-axis time zoom** on the response-time chart — the zoom
  window lives in the URL (`graphFrom`/`graphTo`) and drives a **server-side fetch of just that
  window** (picking a finer aggregation tier for narrow spans); the selected point is also
  URL-persisted (`graphSelected`), so a shared link reproduces both the zoomed window and the
  highlighted result with its details; "Reset zoom" button + double-click reset; touch-drag
  works on mobile
* **admin:** new super-admin **"Aggregation" server-settings tab** to configure the three
  retention windows (raw→hour in hours, hour→day in days, day→month in months) on the live
  `performance.aggregation_retention_*` parameters — server-side write validation (integer
  `>= 1`, else `VALIDATION_ERROR`), client-side floors, and inline notes that changes never
  re-aggregate or restore already-rolled-up data
* **aggregation:** tighter default retention — hourly rows now roll up after **7 days** (was 30)
  and daily rows after **2 months** (was 12); raw stays 24h. Values remain configurable via the
  new Aggregation tab (**behavior change**: shortens how far back granular history stays
  queryable for deployments on defaults)
* **realtime:** WebSocket authentication moved to the **HTTP level, before the upgrade** — the
  handshake authenticates via `Authorization: Bearer` header or the `access_token` cookie
  (header wins) and answers a bad/missing token with a plain **HTTP `401`** instead of
  upgrading-then-closing; the in-band `{"type":"auth","token":…}` message and the
  `SP_REALTIME_AUTH_GRACE` grace window are **removed** (**breaking** for custom WS clients that
  authenticated in-band — send the token as a header or cookie instead); org-scope (`4403`) and
  disabled (`4404`) remain post-upgrade close codes, `4401` now means mid-connection token
  expiry only
* **integrations (email):** notification emails can target **multiple recipient addresses** —
  chip/tag input with paste support (comma/semicolon/space/newline separators), per-address
  validation with invalid chips flagged in red and blocking save, deduplication, and
  mobile-friendly tap targets

### Bug Fixes

* **incidents:** `GET /api/v1/orgs/:org/incidents?checkUid=…` no longer **500s when given a
  check slug** — the identifier resolves slug-or-uid exactly like `/results`, and an unknown
  identifier returns an empty page instead of an error (or an unfiltered list); the check detail
  page now passes the resolved uid (#127)
* **dash0 (checks):** dependency edges pointing at a **deleted check** no longer render as bogus
  bare "Hard"/"Soft" badges — orphaned edges are filtered out of the API response, a check's
  dependency rows are now cleaned up when it is deleted, and the UI falls back to a muted
  "Unknown check" label for any unresolved ref (#129)

## [0.3.0](https://github.com/fclairamb/solidping/compare/v0.2.3...v0.3.0) (2026-07-12)


### Features

* **checks:** new **RDP** protocol check type — pre-auth X.224 negotiation with NLA and
  certificate-expiry knobs
* **checks:** optional **per-check timeout** field (1–30s) in the shared check form; server-side
  30s cap, execution context = timeout + 1s
* **checks:** **configurable global check timeout** (default 15s), execution context = timeout +
  1s
* **checks:** **export format v2** — defaults block, human-readable durations, and deterministic
  ordering (group empty-last, then slug)
* **dash0:** badges page check picker swapped the capped `Select` for a live-search
  `CheckPicker`
* **dash0:** AI assistants (**MCP**) page moved under Account with a command-palette entry
  (findable by "MCP" or "AI"); legacy paths redirect
* **dash0:** empty-state onboarding hero now offers the MCP / AI path for creating checks
  (mobile-usable)
* **status:** rich link previews — per-page **Open Graph** metadata injected into served status
  pages, plus a branded 1200×630 default image
* **admin:** region slugs resolve to friendly "{emoji} {name}" labels (e.g. "EU1 (default)") on
  admin surfaces, seeded from `SP_REGIONS`
* **integrations:** the "Default for new checks" toggle now starts **enabled** when creating an
  integration
* **i18n:** idiomatic FR/ES/DE auth-page headline translations replacing literal calques
* **escalation/on-call:** escalation policies and on-call schedules drop their unused `slug` —
  both are addressed by `uid` only now (API routes, dashboard links); old slug-form URLs return
  `404` (**breaking**: the `slug` field is gone from create/update/response payloads)
* **cli:** the `sp` CLI now covers the full API surface — ~20 new command groups (channels +
  per-check bindings, status-pages/status-updates, maintenance-windows,
  check-groups/severities/labels/regions/check-types, on-call schedules + escalation-policies,
  orgs/settings/invitations/membership-requests, entitlements/files/email-suppressions, jobs
  admin & stats + check-jobs, server & system ops, notifications + routes/contacts, and auth
  self-service) plus the previously-missing operations on existing groups (incident
  ack/snooze/resolve, check validate/clone, dependency update/graph, results get, availability,
  discovery, heartbeat send); the OpenAPI spec and generated client were backfilled to match
* **dash0:** the check create/edit form was restructured with **progressive disclosure** — an
  always-visible Identity/Scheduling/Notifications core plus collapsed-by-default sections
  (Authentication, Organization, Dependencies, Incident tracking, Flapping, Advanced) with
  header value-summaries and auto-expand on validation error; adds a reusable
  `CollapsibleSection` primitive and refactors the form behind a per-check-type module registry
  (one serializer feeds both the preview and the submit), and extends/documents the
  `/checks/new` query-param prefill

### Bug Fixes

* **realtime:** fix an EventNotifier listener leak — `GetJobWait` leaked one channel per
  processed job and eventually silenced the realtime WebSocket with zero logs; adds `Unlisten`,
  a non-stacking Postgres keepalive ping, and a listener-growth warning
* **dash0:** unify the `useCheck` query key so a live check update fetches the check **once, not
  twice** (single canonical cache entry)
* **dash0:** incidents and checks list pages now subscribe to live updates (they never
  registered a live scope, so they only updated on reload)
* **mcp:** method-aware `/api/v1/mcp` (GET redirect/405, DELETE session termination) and JSON
  404 for unmatched `/api/` paths — a browser GET no longer falls through to the web UI
* **rate-limiting:** key authenticated buckets by bearer token with a per-IP cap, fix off-by-one
  XFF client-IP extraction, and coalesce live-hint cache invalidations to damp refetch storms
* **auth:** SSO callbacks now set the `access_token` cookie so MCP OAuth consent skips the
  login-page bounce
* **checks (DNS):** repair the DNS check form — bind Domain to the host key, add DNS-server and
  record-type fields, and load samples correctly
* **checks (DNSBL):** treat Spamhaus `127.255.255.x` replies as error codes rather than genuine
  listings (fixes false-positive blocklist hits)
* **dash0 (DNSBL):** render the DNSBL result card with human-readable Spamhaus status-code
  labels
* **status:** the status-page Atom feed no longer 500s on Postgres — bind `status_page_uid`
  through bun (`$1` → `?`)
* **aggregation:** fix a poison-pill loop where marker-only result buckets re-aggregated
  forever, duplicating `hour` rollup rows and scheduler jobs unbounded — lifecycle markers are
  excluded from work discovery, aggregation only reschedules immediately when it made real
  progress, aggregated writes are idempotent upserts, and a NULL-region-proof unique index
  closes the duplicate hole (the v0.5.0 migration dedupes existing rows); rollup retention now
  comes from global `performance.*` parameters
* **aggregation:** fix an FK-orphan poison pill where a `results` row whose check was
  hard-deleted failed the rollup insert and permanently halted the org's aggregation — orphaned
  buckets are skipped in discovery, the job always reschedules its follow-up after a stage
  error, SQLite enforces foreign keys on every connection, and the v0.5.0 migration purges any
  existing orphans
* **jobs:** the `jobs` table no longer grows unbounded — a daily `jobs_cleanup` job soft-deletes
  finished jobs after 48h and hard-deletes them 24h later (retry-chains drained tail-first),
  with thresholds configurable via `performance.*` parameters

## [0.2.3](https://github.com/fclairamb/solidping/compare/v0.2.2...v0.2.3) (2026-07-10)


### Bug Fixes

* **slack:** send `conversations.list`/`users.list` parameters form-encoded so Slack honors
  `types`/`limit`/`cursor`. Sending them in a JSON body made Slack fall back to defaults (100
  items, first page only, public channels only), so the destination picker silently dropped
  private channels (e.g. `#solidping-dev`) and every channel past the first 100
  ([#119](https://github.com/fclairamb/solidping/issues/119))
  ([46df1de](https://github.com/fclairamb/solidping/commit/46df1deea992db3e1a64751a94ca3549cb10f4f0))
* **slack:** de-duplicate destination channels and users by ID and stop pagination on a
  non-advancing/repeating cursor, fixing the picker listing each channel dozens of times
  ([#119](https://github.com/fclairamb/solidping/issues/119))
  ([46df1de](https://github.com/fclairamb/solidping/commit/46df1deea992db3e1a64751a94ca3549cb10f4f0))
* **dash0:** preserve the deep `returnTo` destination through third-party (OAuth/SSO) login
  instead of always landing on the organization root
  ([#119](https://github.com/fclairamb/solidping/issues/119))
  ([46df1de](https://github.com/fclairamb/solidping/commit/46df1deea992db3e1a64751a94ca3549cb10f4f0))
* **realtimews:** align the WebSocket handshake organization check with the REST middleware,
  denying cross-org database super-admin access
  ([#119](https://github.com/fclairamb/solidping/issues/119))
  ([46df1de](https://github.com/fclairamb/solidping/commit/46df1deea992db3e1a64751a94ca3549cb10f4f0))

## [0.2.2](https://github.com/fclairamb/solidping/compare/v0.2.1...v0.2.2) (2026-07-09)


### Features

* **auth:** enterprise SSO — generic OAuth2/OIDC provider (discovery + ID-token validation,
  `email_verified` gating against account-takeover), SAML 2.0 SP (`crewjam/saml`, full assertion
  validation, metadata endpoint), and LDAP/AD bind auth (search-then-bind, RFC-4515 escaping,
  super-admin lockout guard), all sharing `maxSsoUsers` entitlement counting and `UserProvider`
  linking ([#118](https://github.com/fclairamb/solidping/issues/118))
  ([4f9cfeb](https://github.com/fclairamb/solidping/commit/4f9cfebb010d1846b6486518d4df7307cc0d2289))
* **auth:** per-org configurable max session duration — `auth.session_max_duration` system
  parameter with a per-org override on the org settings API
  ([#118](https://github.com/fclairamb/solidping/issues/118))
  ([4f9cfeb](https://github.com/fclairamb/solidping/commit/4f9cfebb010d1846b6486518d4df7307cc0d2289))
* **dash0:** multi-region response-time chart shows red failure segments and always-visible
  failure dots even on dense views ([#118](https://github.com/fclairamb/solidping/issues/118))
  ([4f9cfeb](https://github.com/fclairamb/solidping/commit/4f9cfebb010d1846b6486518d4df7307cc0d2289))
* **dash0:** colored status badges in "Checks at a glance" and the pinned check-result box
  ([#118](https://github.com/fclairamb/solidping/issues/118))
  ([4f9cfeb](https://github.com/fclairamb/solidping/commit/4f9cfebb010d1846b6486518d4df7307cc0d2289))
* **incidents:** restyled ack magic-link page with a countdown redirect to the incident
  ([#118](https://github.com/fclairamb/solidping/issues/118))
  ([4f9cfeb](https://github.com/fclairamb/solidping/commit/4f9cfebb010d1846b6486518d4df7307cc0d2289))


### Bug Fixes

* **auth:** sessions no longer die ~1h after login — repaired the token-refresh chain and an
  OAuth handoff that dropped the refresh token
  ([#118](https://github.com/fclairamb/solidping/issues/118))
  ([4f9cfeb](https://github.com/fclairamb/solidping/commit/4f9cfebb010d1846b6486518d4df7307cc0d2289))
* **auth:** creating an org from `/no-org` now mints an org-scoped session token instead of
  leaving every API call 403'ing ([#118](https://github.com/fclairamb/solidping/issues/118))
  ([4f9cfeb](https://github.com/fclairamb/solidping/commit/4f9cfebb010d1846b6486518d4df7307cc0d2289))
* **auth:** `auth.Service` reads overlaid `AuthConfig` fields (registration-disabled, session
  cap) live instead of from a frozen snapshot
  ([#118](https://github.com/fclairamb/solidping/issues/118))
  ([4f9cfeb](https://github.com/fclairamb/solidping/commit/4f9cfebb010d1846b6486518d4df7307cc0d2289))
* **auth:** a zero-org session is kept alive — `/auth/me` returns no-org info instead of
  401-logging-out the user ([#118](https://github.com/fclairamb/solidping/issues/118))
  ([4f9cfeb](https://github.com/fclairamb/solidping/commit/4f9cfebb010d1846b6486518d4df7307cc0d2289))
* **dash0:** deep links survive login — every post-login path resolves through a shared
  `returnTo` resolver with a tightened same-origin open-redirect guard
  ([#118](https://github.com/fclairamb/solidping/issues/118))
  ([4f9cfeb](https://github.com/fclairamb/solidping/commit/4f9cfebb010d1846b6486518d4df7307cc0d2289))
* **dash0:** uptime-bar badge shows the full 7d/30d/90d history instead of only 1/2/3 days
  ([#118](https://github.com/fclairamb/solidping/issues/118))
  ([4f9cfeb](https://github.com/fclairamb/solidping/commit/4f9cfebb010d1846b6486518d4df7307cc0d2289))
* **dash0:** `validateSearch` boolean query-params (`showSuppressed`, `graphFull`) no longer
  silently no-op from string-vs-bool coercion
  ([#118](https://github.com/fclairamb/solidping/issues/118))
  ([4f9cfeb](https://github.com/fclairamb/solidping/commit/4f9cfebb010d1846b6486518d4df7307cc0d2289))
* **checks:** `created` lifecycle results are no longer swallowed by aggregation
  ([#118](https://github.com/fclairamb/solidping/issues/118))
  ([4f9cfeb](https://github.com/fclairamb/solidping/commit/4f9cfebb010d1846b6486518d4df7307cc0d2289))
* **slack:** channel/user pickers paginate (cursor) so large workspaces are fully searchable
  ([#118](https://github.com/fclairamb/solidping/issues/118))
  ([4f9cfeb](https://github.com/fclairamb/solidping/commit/4f9cfebb010d1846b6486518d4df7307cc0d2289))
* **devloop:** hard-cap the rotating log so a newline-less/hot-looping child can't grow
  `logs/backend.log` without bound ([#118](https://github.com/fclairamb/solidping/issues/118))
  ([4f9cfeb](https://github.com/fclairamb/solidping/commit/4f9cfebb010d1846b6486518d4df7307cc0d2289))
* **deps:** update go dependencies (non-major)
  ([#113](https://github.com/fclairamb/solidping/issues/113))
  ([8d8debd](https://github.com/fclairamb/solidping/commit/8d8debd2ec5aa1870e7058bf83a53b9614cb49da))
* **deps:** update go dependencies (non-major)
  ([#115](https://github.com/fclairamb/solidping/issues/115))
  ([d53dafa](https://github.com/fclairamb/solidping/commit/d53dafa57ef824fbdb0bf40b1d836c9acdd90f14))
* **deps:** update go dependencies (non-major)
  ([#116](https://github.com/fclairamb/solidping/issues/116))
  ([179d2f5](https://github.com/fclairamb/solidping/commit/179d2f50bef2761cda3e35cff7e7dca6e4acbc2e))

## [0.2.1](https://github.com/fclairamb/solidping/compare/v0.2.0...v0.2.1) (2026-07-08)


### Features

* **dash0:** one-click MCP connector setup — AI assistants page with a URL-only OAuth flow,
  per-client icons, shared copy/collapsible code primitives
  ([#111](https://github.com/fclairamb/solidping/issues/111))
  ([d105be4](https://github.com/fclairamb/solidping/commit/d105be45792a8648aa551c853da95c98e83b98b7))
* **dash0:** Recent activity links directly to the originating incident/check and shows the
  channel name; incident lifecycle events enriched with check UID/name
  ([#111](https://github.com/fclairamb/solidping/issues/111))
  ([d105be4](https://github.com/fclairamb/solidping/commit/d105be45792a8648aa551c853da95c98e83b98b7))
* **entitlements:** SaaS Free-plan defaults now match the billing Free plan (10 checks, 6/min,
  no SSO), with a backend-driven "Free"/"Team"/"Self-hosted" plan display identity
  ([#111](https://github.com/fclairamb/solidping/issues/111))
  ([d105be4](https://github.com/fclairamb/solidping/commit/d105be45792a8648aa551c853da95c98e83b98b7))
* **devloop:** `make dev`/`make dev-test` supervise dash0 and status0 with size-rotated
  per-process logs instead of unbounded raw output
  ([#111](https://github.com/fclairamb/solidping/issues/111))
  ([d105be4](https://github.com/fclairamb/solidping/commit/d105be45792a8648aa551c853da95c98e83b98b7))


### Bug Fixes

* **checks:** list endpoint no longer overfetches O(retention) raw rows per check for
  `lastResult` — one row per check via `DISTINCT ON`
  ([#111](https://github.com/fclairamb/solidping/issues/111))
  ([d105be4](https://github.com/fclairamb/solidping/commit/d105be45792a8648aa551c853da95c98e83b98b7))
* **e2e:** dashboard E2E suite flaked on per-test login contention; authenticate once per
  Playwright worker instead of once per test
  ([#111](https://github.com/fclairamb/solidping/issues/111))
  ([d105be4](https://github.com/fclairamb/solidping/commit/d105be45792a8648aa551c853da95c98e83b98b7))
* **db:** embedded-Postgres orphan sweep + watchdog reclaims leaked dev/test instances left
  behind by crashed processes ([#111](https://github.com/fclairamb/solidping/issues/111))
  ([d105be4](https://github.com/fclairamb/solidping/commit/d105be45792a8648aa551c853da95c98e83b98b7))
* **realtime:** check-detail live subscription used the URL slug instead of the canonical uid,
  silently breaking live updates on slug-based check URLs
  ([#111](https://github.com/fclairamb/solidping/issues/111))
  ([d105be4](https://github.com/fclairamb/solidping/commit/d105be45792a8648aa551c853da95c98e83b98b7))
* **e2e:** hardcoded `localhost:4000` in several spec files ignored `E2E_BASE_URL`, breaking
  test runs against non-default servers
  ([#111](https://github.com/fclairamb/solidping/issues/111))
  ([d105be4](https://github.com/fclairamb/solidping/commit/d105be45792a8648aa551c853da95c98e83b98b7))
* **checkworker:** check results fell back to a null region for default-region checks instead of
  the executing worker's own region ([#111](https://github.com/fclairamb/solidping/issues/111))
  ([d105be4](https://github.com/fclairamb/solidping/commit/d105be45792a8648aa551c853da95c98e83b98b7))
* **notifications:** a malformed notification UID errored on the Postgres `uuid` column cast
  instead of rendering the friendly not-found state
  ([#111](https://github.com/fclairamb/solidping/issues/111))
  ([d105be4](https://github.com/fclairamb/solidping/commit/d105be45792a8648aa551c853da95c98e83b98b7))
* **dash0:** live-socket CONNECTING crash + route-level error boundaries
  ([#108](https://github.com/fclairamb/solidping/issues/108))
  ([008c015](https://github.com/fclairamb/solidping/commit/008c015761d958b53f32ec1a956f0300230af7b1))
* **deps:** update go dependencies (non-major)
  ([#109](https://github.com/fclairamb/solidping/issues/109))
  ([ec616d4](https://github.com/fclairamb/solidping/commit/ec616d4759118d4027cb673909b57bc876dcd554))
* **deps:** update module github.com/oapi-codegen/oapi-codegen/v2 to v2.7.2
  ([#110](https://github.com/fclairamb/solidping/issues/110))
  ([09d6ad0](https://github.com/fclairamb/solidping/commit/09d6ad0890c752442cc7a26f96227e7866da7502))
* **deps:** update module github.com/ohler55/ojg to v1.28.2
  ([#107](https://github.com/fclairamb/solidping/issues/107))
  ([335615c](https://github.com/fclairamb/solidping/commit/335615c7db9ef8b3abb0233ccff3e2f4d17792ac))
* **deps:** update module github.com/wneessen/go-mail to v0.8.0
  ([#103](https://github.com/fclairamb/solidping/issues/103))
  ([aa533c1](https://github.com/fclairamb/solidping/commit/aa533c104e173acf220848e1797f8b94e18ae4a5))
* Slack multi-org, region filtering, mail-checker hang fixes, live-status dot
  ([#100](https://github.com/fclairamb/solidping/issues/100))
  ([35f3aa2](https://github.com/fclairamb/solidping/commit/35f3aa23d8f20b605313ed94159942a10c7a6bef))

## [0.2.0](https://github.com/fclairamb/solidping/compare/v0.1.0...v0.2.0) (2026-07-04)


### Features

* **realtime:** replace SSE with a WebSocket transport with per-entity subscriptions — v1
  shipped org-scoped SSE hint events where a connection got every hint for its org; v2 is a
  clean swap (not yet released, so no deprecation window) to a WebSocket transport where a
  connection receives nothing until it subscribes to a `check` (by uid) or a
  `checks`/`incidents`/`events`/`jobs` collection scope, with a
  pre-authenticated-or-in-band-message handshake, storm collapse above 64 distinct check uids in
  one flush window, scope-keyed dirty-set dispatch, subscription caps, and a dash0 refcounted
  subscription registry with per-scope poll-stretch gating
  ([#89](https://github.com/fclairamb/solidping/issues/89))
  ([73ff047](https://github.com/fclairamb/solidping/commit/73ff04718b98d63855a6d40fd41e56caa6e0c8ed))
* **scheduler:** check-execution fairness — WFQ-style claim ordering (`effective_scheduled_at`),
  per-plan tier credit, cost EWMA ([#89](https://github.com/fclairamb/solidping/issues/89))
  ([73ff047](https://github.com/fclairamb/solidping/commit/73ff04718b98d63855a6d40fd41e56caa6e0c8ed))
* **scheduler:** fast/slow check lanes — `lane` smallint on `check_jobs`, hysteresis classifier,
  partial claim indexes, reservation-style two-SELECT claim with a reserved fast floor
  (`fast_lane_reserved`, borrowing allowed), `busySlow` accounting + lane metrics
  ([#89](https://github.com/fclairamb/solidping/issues/89))
  ([73ff047](https://github.com/fclairamb/solidping/commit/73ff04718b98d63855a6d40fd41e56caa6e0c8ed))
* **scheduler:** heavy-check demand control — server-side `MinPeriod` validation on create/PATCH
  (browser 60s, js 30s, global 10s floor; sleep/internal exempt), read-only `scheduling` block
  (cost/delay EWMA, duty cycle) on check detail with a ≥50% duty-cycle warning, cost-aware
  execution timeout on by default ([#89](https://github.com/fclairamb/solidping/issues/89))
  ([73ff047](https://github.com/fclairamb/solidping/commit/73ff04718b98d63855a6d40fd41e56caa6e0c8ed))
* **scheduler:** sleep checker + browser-to-sleep harness for scheduler load testing;
  cost-distribution management endpoint
  ([#89](https://github.com/fclairamb/solidping/issues/89))
  ([73ff047](https://github.com/fclairamb/solidping/commit/73ff04718b98d63855a6d40fd41e56caa6e0c8ed))
* **discovery:** discovery foundation, container discovery, Kubernetes discovery, and a
  Kubernetes checker ([#89](https://github.com/fclairamb/solidping/issues/89))
  ([73ff047](https://github.com/fclairamb/solidping/commit/73ff04718b98d63855a6d40fd41e56caa6e0c8ed))
* **maintenance-windows:** dash0 UI, status0 badge, recurrence (backend + frontend),
  breadcrumbs/timezone polish ([#89](https://github.com/fclairamb/solidping/issues/89))
  ([73ff047](https://github.com/fclairamb/solidping/commit/73ff04718b98d63855a6d40fd41e56caa6e0c8ed))
* **availability:** server-side availability-statistics API — real per-period measurements
  replacing the client-side estimate; status pages exclude lifecycle results; uptime bar
  data-source parity; 24h hourly history period; dashboard KPI tile removed in favor of the
  server numbers ([#89](https://github.com/fclairamb/solidping/issues/89))
  ([73ff047](https://github.com/fclairamb/solidping/commit/73ff04718b98d63855a6d40fd41e56caa6e0c8ed))
* **checks:** NTP checker ([#89](https://github.com/fclairamb/solidping/issues/89))
  ([73ff047](https://github.com/fclairamb/solidping/commit/73ff04718b98d63855a6d40fd41e56caa6e0c8ed))
* **checks:** grey status dot for disabled checks
  ([#89](https://github.com/fclairamb/solidping/issues/89))
  ([73ff047](https://github.com/fclairamb/solidping/commit/73ff04718b98d63855a6d40fd41e56caa6e0c8ed))
* **auth:** configurable password hashing, plus a Server Settings UI and rehash-on-change
  ([#89](https://github.com/fclairamb/solidping/issues/89))
  ([73ff047](https://github.com/fclairamb/solidping/commit/73ff04718b98d63855a6d40fd41e56caa6e0c8ed))
* **auth:** Microsoft OAuth tenant ID setting
  ([#89](https://github.com/fclairamb/solidping/issues/89))
  ([73ff047](https://github.com/fclairamb/solidping/commit/73ff04718b98d63855a6d40fd41e56caa6e0c8ed))
* memory runtime guardrails + consumption analysis
  ([#89](https://github.com/fclairamb/solidping/issues/89))
  ([73ff047](https://github.com/fclairamb/solidping/commit/73ff04718b98d63855a6d40fd41e56caa6e0c8ed))
* **incidents:** adaptive recovery redesigned as capped flapping backoff, with
  confirmation/recovery probe-count estimates
  ([#89](https://github.com/fclairamb/solidping/issues/89))
  ([73ff047](https://github.com/fclairamb/solidping/commit/73ff04718b98d63855a6d40fd41e56caa6e0c8ed))
* **db:** consolidate migrations into a v0.2.0 baseline delta; collapse OAuth storage from three
  dedicated tables to reusing `state_entries`/`user_tokens`
  ([#89](https://github.com/fclairamb/solidping/issues/89))
  ([73ff047](https://github.com/fclairamb/solidping/commit/73ff04718b98d63855a6d40fd41e56caa6e0c8ed))


### Bug Fixes

* **deps:** update dependency recharts to v3.9.2
  ([#97](https://github.com/fclairamb/solidping/issues/97))
  ([c7917cc](https://github.com/fclairamb/solidping/commit/c7917ccd891e0e1c54d879183982333d1e8cceb4))
* **deps:** update github.com/dop251/goja digest to b07b744
  ([#90](https://github.com/fclairamb/solidping/issues/90))
  ([3f33ee6](https://github.com/fclairamb/solidping/commit/3f33ee65bb13b0f3b81c8ddb72e347b311f8b0cc))
* **deps:** update go dependencies (non-major)
  ([#92](https://github.com/fclairamb/solidping/issues/92))
  ([138e3ae](https://github.com/fclairamb/solidping/commit/138e3ae58b99630331adf7033fe672a09268b7c3))
* **realtime:** stale OAuth-consent `access_token` cookie fail-fast rejected the WS handshake
  instead of falling through to fresh in-band auth; plain result writes didn't invalidate the
  check/checks cache, drifting "last checked" stale
  ([#89](https://github.com/fclairamb/solidping/issues/89))
  ([73ff047](https://github.com/fclairamb/solidping/commit/73ff04718b98d63855a6d40fd41e56caa6e0c8ed))
* **slack:** Socket Mode parameter fix ([#89](https://github.com/fclairamb/solidping/issues/89))
  ([73ff047](https://github.com/fclairamb/solidping/commit/73ff04718b98d63855a6d40fd41e56caa6e0c8ed))
* **incidents:** grouped-incident duplicate-resolved-notification fix; fast-relapse incident
  reopen fix ([#89](https://github.com/fclairamb/solidping/issues/89))
  ([73ff047](https://github.com/fclairamb/solidping/commit/73ff04718b98d63855a6d40fd41e56caa6e0c8ed))


### Miscellaneous Chores

* retry release-as trailer for v0.2.0 ([#98](https://github.com/fclairamb/solidping/issues/98))
  ([fb8e011](https://github.com/fclairamb/solidping/commit/fb8e0112f28833e53c52e5278634b6fbe01d1ce6))

## [0.1.0](https://github.com/fclairamb/solidping/compare/v0.0.0...v0.1.0) (2026-06-22)


### Features

* add check type registry, sample configs, notification senders, and observability integrations
  ([eea049e](https://github.com/fclairamb/solidping/commit/eea049e59f998cc0247110fc86d2617b31aedff8))
* **status:** first-class `Warning` (live) + `Degraded` (aggregated rollup) status values across
  all three status enums; Warning counts as up for availability and is incident-neutral (never
  opens/resolves an incident); aggregation promotes a non-failing window containing a Warning to
  Degraded ([#85](https://github.com/fclairamb/solidping/issues/85))
  ([936d830](https://github.com/fclairamb/solidping/commit/936d8304af930542c7a341353eb08a7708aa668a))
* **checks:** SSL graduated expiry — two-tier `warningDays`/`criticalDays`, expiry decided by
  the whole-chain minimum, chain-report output + UI; warning tier is amber (no page), critical
  is Down (pages) ([#85](https://github.com/fclairamb/solidping/issues/85))
  ([936d830](https://github.com/fclairamb/solidping/commit/936d8304af930542c7a341353eb08a7708aa668a))
* **checks:** Docker restart-loop detection — opt-in heuristic; a running-but-crash-looping
  container reports Warning (doesn't page), not-running/unhealthy still reports Down
  ([#85](https://github.com/fclairamb/solidping/issues/85))
  ([936d830](https://github.com/fclairamb/solidping/commit/936d8304af930542c7a341353eb08a7708aa668a))
* **mcp:** OAuth 2.1 — turns SolidPing into an embedded OAuth 2.1 authorization server for the
  MCP endpoint: discovery, RFC 8707 audience binding, authorize/consent/token with mandatory
  PKCE S256, single-use codes, rotating refresh, RFC 7591 dynamic client registration with a
  loopback exception; PAT-bearer back-compat preserved
  ([#85](https://github.com/fclairamb/solidping/issues/85))
  ([936d830](https://github.com/fclairamb/solidping/commit/936d8304af930542c7a341353eb08a7708aa668a))
* config-as-code — `POST /orgs/:org/checks/apply` (+ `sp apply`) reconciling the existing export
  format: managed-label scope, dry-run/diff, delete-by-absence gated by prune + managed-label +
  a deletion cap, `${env:}`/`${param:}` secret references resolved server-side;
  `sp checks export`/`import` added ([#85](https://github.com/fclairamb/solidping/issues/85))
  ([936d830](https://github.com/fclairamb/solidping/commit/936d8304af930542c7a341353eb08a7708aa668a))
* **dash0:** check-detail header action toolbar drops onto its own row so a long check name no
  longer squeezes it ([#85](https://github.com/fclairamb/solidping/issues/85))
  ([936d830](https://github.com/fclairamb/solidping/commit/936d8304af930542c7a341353eb08a7708aa668a))
* **dash0:** destructive button gets red-tinted elevation tokens so Delete matches the Save
  button's hover lift ([#85](https://github.com/fclairamb/solidping/issues/85))
  ([936d830](https://github.com/fclairamb/solidping/commit/936d8304af930542c7a341353eb08a7708aa668a))
* refresh the brand mark's favicon set — the 4 favicon/touch PNGs re-rendered from the new
  `logo.svg` ([#85](https://github.com/fclairamb/solidping/issues/85))
  ([936d830](https://github.com/fclairamb/solidping/commit/936d8304af930542c7a341353eb08a7708aa668a))
* **jobs:** admin Jobs observability page with status and type filters
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **jobs:** export background-job metrics to Prometheus
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **jobs:** reap stuck running jobs via a stuck-job reaper
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **jobs:** add Jobs section breadcrumbs
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **notifications:** delivery detail page capturing delivery artifacts (status, bodies, timings)
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **notifications:** flat notification route with source breadcrumb and integration notification
  history ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **notifications:** show notification durations in days
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **integrations:** rename Channels to Integrations across the dashboard
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **integrations:** stamp a device label on webpush integration subscriptions
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **integrations:** integration edit page save / send-test button states
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **slack:** link the monitor name and status tags in Slack notifications to the dashboard
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **dash0:** dashboard "checks at a glance" overview
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **dash0:** redesign the checks-list label filter as a faceted picker
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **dash0:** standardize every list and section page on the canonical PageHeader component
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **dash0:** check-detail header keeps its actions inline, shrinking to icon-only on mobile
  instead of an overflow menu ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **badges:** add a Badges button to the check-detail header linking to the badge builder
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **badges:** badge contextual labels; badges link back to their originating check
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **dash0:** uptime bar colours each segment by a segment-width percentage threshold
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **incidents:** restyle incident-detail action buttons (icons and layout)
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **discovery:** discovery detail back arrow and desktop refresh control
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **status-pages:** status-pages detail back-arrow placement in the action cluster;
  status-updates "new" button placement
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **auth:** remember the last authentication method and propose it first on login
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **auth:** login page polish — inline forgot-password link, tighter dividers, passkey as a link
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **entitlements:** SaaS entitlements with a per-org usage page (maxChecks, maxChecksPerMinute,
  SSO users) ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* refresh the brand mark — high-fidelity logo and favicon matching solidping.io
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **checkworker:** reduce per-result DB round-trips in the check-worker hot path
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **discovery:** raise `MaxScanChunks` from 256 to 4096 and add a large-range CIDR warning in
  the UI ([#73](https://github.com/fclairamb/solidping/issues/73))
  ([a976856](https://github.com/fclairamb/solidping/commit/a976856d541d7216e7172486a8cc89cba0a5759d))
* **status-updates:** move the status-update badge to the right side of the status update card
  ([#73](https://github.com/fclairamb/solidping/issues/73))
  ([a976856](https://github.com/fclairamb/solidping/commit/a976856d541d7216e7172486a8cc89cba0a5759d))
* **webpush:** foundation — VAPID keypair lifecycle, `app_settings` KV table, service worker,
  subscription hook, and enable button ([#73](https://github.com/fclairamb/solidping/issues/73))
  ([a976856](https://github.com/fclairamb/solidping/commit/a976856d541d7216e7172486a8cc89cba0a5759d))
* **webpush:** dispatch web push to escalation policy users and org-channel subscribers, plus a
  test-send endpoint ([#73](https://github.com/fclairamb/solidping/issues/73))
  ([a976856](https://github.com/fclairamb/solidping/commit/a976856d541d7216e7172486a8cc89cba0a5759d))
* **badges:** buffer numeric width/minWidth inputs in local state, committing to the URL on
  blur, so intermediate typing values aren't rejected by route validation
  ([#73](https://github.com/fclairamb/solidping/issues/73))
  ([a976856](https://github.com/fclairamb/solidping/commit/a976856d541d7216e7172486a8cc89cba0a5759d))
* custom user-agent, refresh checks, vite plugin switch, CI updates
  ([#1](https://github.com/fclairamb/solidping/issues/1))
  ([cc00858](https://github.com/fclairamb/solidping/commit/cc00858249a731c46e96d2105d3d4c9e49674656))
* documentation site served at /docs (co-located in web/docs)
  ([#88](https://github.com/fclairamb/solidping/issues/88))
  ([27d9ccd](https://github.com/fclairamb/solidping/commit/27d9ccd4ec933979a5c788be5fdde44f177c61e7))
* email check frontend (spec 03) ([#30](https://github.com/fclairamb/solidping/issues/30))
  ([aebd106](https://github.com/fclairamb/solidping/commit/aebd1062b8a64d7bbc1ef1c99ba332a664432c80))
* email inbox foundation via JMAP (spec 01)
  ([#24](https://github.com/fclairamb/solidping/issues/24))
  ([0f3b0c1](https://github.com/fclairamb/solidping/commit/0f3b0c1a777ed65b84a28550ab5b9f30743b7fa4))
* email passive checks (spec 02) ([#27](https://github.com/fclairamb/solidping/issues/27))
  ([ba5536f](https://github.com/fclairamb/solidping/commit/ba5536f540257dfec2571ce39a39b0fdabe1de53))
* **entitlements:** trim to MaxSSOUsers + MaxChecksPerMinute + status page history fixes
  ([#50](https://github.com/fclairamb/solidping/issues/50))
  ([a007de0](https://github.com/fclairamb/solidping/commit/a007de0fc3774b209fa35e5e5d1693e63d7f0b4b))
* **entitlements:** trim to MaxSSOUsers + MaxChecksPerMinute, enforce both
  ([#49](https://github.com/fclairamb/solidping/issues/49))
  ([d25cc5f](https://github.com/fclairamb/solidping/commit/d25cc5fe794669115c03ab5fe37f4890d9c0aeae))
* group incident correlation (spec 04 backend v1)
  ([#31](https://github.com/fclairamb/solidping/issues/31))
  ([1883986](https://github.com/fclairamb/solidping/commit/18839861b23250d74cd4abe3e64d7c1a67c8f617))
* **observability:** instrument hot path + add bench harness
  ([#60](https://github.com/fclairamb/solidping/issues/60))
  ([c6604cc](https://github.com/fclairamb/solidping/commit/c6604cc1dbe72b6447c7240a23f22a7211d04b13))
* **oncall:** searchable timezone dropdown + sidebar logo polish
  ([#46](https://github.com/fclairamb/solidping/issues/46))
  ([4396898](https://github.com/fclairamb/solidping/commit/4396898f09d40daf9a841dd7b92c18b922fd0008))
* per-IP HTTP rate limiting and concurrency limiting
  ([#59](https://github.com/fclairamb/solidping/issues/59))
  ([f9cc273](https://github.com/fclairamb/solidping/commit/f9cc2736e55fe7f0fbd8673a9652e63df4cd1b80))
* soften HTTP rate limits with bounded queues + request timeout
  ([#63](https://github.com/fclairamb/solidping/issues/63))
  ([025501b](https://github.com/fclairamb/solidping/commit/025501bc874b3c903b6d5b1f101739cf23c2958f))
* SolidPing — distributed uptime monitoring platform
  ([eef4383](https://github.com/fclairamb/solidping/commit/eef4383fdeff1219159714db70510b7b6c8067b0))
* **statuspages:** drag-and-drop resource reordering + dash conventions
  ([#41](https://github.com/fclairamb/solidping/issues/41))
  ([cf910d4](https://github.com/fclairamb/solidping/commit/cf910d469e239ca02172a9f18fe01a065fdf626f))


### Bug Fixes

* **deps:** update dependency i18next to v26
  ([#26](https://github.com/fclairamb/solidping/issues/26))
  ([d5d1b7e](https://github.com/fclairamb/solidping/commit/d5d1b7edceec47fdc51eec2f4bad16e138906108))
* **deps:** update dependency lucide-react to v1
  ([#28](https://github.com/fclairamb/solidping/issues/28))
  ([cdc8e8c](https://github.com/fclairamb/solidping/commit/cdc8e8cc02c18240100586378b3a122d360444d6))
* **deps:** update dependency react-i18next to v17
  ([#29](https://github.com/fclairamb/solidping/issues/29))
  ([13135d8](https://github.com/fclairamb/solidping/commit/13135d85bc9f00f7c46220f1b64b08b9ff5d238e))
* **deps:** update dependency recharts to v3.8.1
  ([#14](https://github.com/fclairamb/solidping/issues/14))
  ([5d95a3b](https://github.com/fclairamb/solidping/commit/5d95a3b99d6de02adae3aeaf7b052fd242c0f114))
* **deps:** update go dependencies (non-major)
  ([#16](https://github.com/fclairamb/solidping/issues/16))
  ([2450f13](https://github.com/fclairamb/solidping/commit/2450f1368d251bc5d74e8c2978145c9da53efef7))
* **deps:** update go dependencies (non-major)
  ([#19](https://github.com/fclairamb/solidping/issues/19))
  ([f842310](https://github.com/fclairamb/solidping/commit/f842310dc631d7461b3e26108ea569bb4b2b8795))
* **deps:** update go dependencies (non-major)
  ([#37](https://github.com/fclairamb/solidping/issues/37))
  ([c020eca](https://github.com/fclairamb/solidping/commit/c020ecaefdb0676eca0b9961c19cbe6f633a40e6))
* **deps:** update go dependencies (non-major)
  ([#44](https://github.com/fclairamb/solidping/issues/44))
  ([ff0bcd0](https://github.com/fclairamb/solidping/commit/ff0bcd0026007fd86c33222aeddaea2f329f7540))
* **deps:** update go dependencies (non-major)
  ([#52](https://github.com/fclairamb/solidping/issues/52))
  ([2e3bc28](https://github.com/fclairamb/solidping/commit/2e3bc2845ffdabdd77db9994d48addb1f91f8e32))
* **deps:** update go dependencies (non-major)
  ([#69](https://github.com/fclairamb/solidping/issues/69))
  ([a65ed4c](https://github.com/fclairamb/solidping/commit/a65ed4ca10bf1e6a0bcfb09f81e43274a424d2b6))
* **deps:** update go dependencies (non-major)
  ([#77](https://github.com/fclairamb/solidping/issues/77))
  ([a0920ff](https://github.com/fclairamb/solidping/commit/a0920ffbe3dc38931acb120d62af4d6f441a3d03))
* **deps:** update go dependencies (non-major) to v1.4.2
  ([#86](https://github.com/fclairamb/solidping/issues/86))
  ([1eb7504](https://github.com/fclairamb/solidping/commit/1eb7504a2d1917183708ffe1b74fe010ef63d329))
* **deps:** update module github.com/aws/aws-sdk-go-v2/config to v1.32.18
  ([#72](https://github.com/fclairamb/solidping/issues/72))
  ([6406537](https://github.com/fclairamb/solidping/commit/64065376412136a54afc3f7542db0212c13bb833))
* **deps:** update module github.com/aws/aws-sdk-go-v2/service/s3 to v1.101.0
  ([#39](https://github.com/fclairamb/solidping/issues/39))
  ([f9c9563](https://github.com/fclairamb/solidping/commit/f9c956369d4c928a849b8bdc59f7340d636ad647))
* **deps:** update module github.com/go-webauthn/webauthn to v0.17.3
  ([#45](https://github.com/fclairamb/solidping/issues/45))
  ([593931a](https://github.com/fclairamb/solidping/commit/593931a9d40999d9225722dbe67b5b237db48427))
* **deps:** update module github.com/go-webauthn/webauthn to v0.17.4
  ([#70](https://github.com/fclairamb/solidping/issues/70))
  ([fca1c97](https://github.com/fclairamb/solidping/commit/fca1c9783398e4a7e951d5a8fa72930c675b8f08))
* **deps:** update module github.com/ibm/sarama to v1.48.1
  ([#47](https://github.com/fclairamb/solidping/issues/47))
  ([93ccf3a](https://github.com/fclairamb/solidping/commit/93ccf3aa1e06d6a1fe25b4557d28a750fbcd2a36))
* **deps:** update module github.com/ibm/sarama to v1.48.2
  ([#54](https://github.com/fclairamb/solidping/issues/54))
  ([e84d868](https://github.com/fclairamb/solidping/commit/e84d868829a3304b2f5ff187b117a5ad6a4dec09))
* **deps:** update module github.com/ibm/sarama to v1.49.0
  ([#64](https://github.com/fclairamb/solidping/issues/64))
  ([fd61bd7](https://github.com/fclairamb/solidping/commit/fd61bd74497828de9057da68215faa8d1323dd14))
* **deps:** update module github.com/oapi-codegen/runtime to v1.4.1
  ([#65](https://github.com/fclairamb/solidping/issues/65))
  ([a3a3e9f](https://github.com/fclairamb/solidping/commit/a3a3e9f378d8768e56838dd15276cd7468d3e1db))
* **deps:** update module github.com/prometheus/common to v0.67.5
  ([#61](https://github.com/fclairamb/solidping/issues/61))
  ([095dd6f](https://github.com/fclairamb/solidping/commit/095dd6fda83f4d1d7ad51bf4e84b19eb9ff2d9fc))
* **deps:** update module github.com/slack-go/slack to v0.24.0
  ([#75](https://github.com/fclairamb/solidping/issues/75))
  ([6e86d5b](https://github.com/fclairamb/solidping/commit/6e86d5b6307bd0b995c0c0153106435cbd5070e7))
* **deps:** update module golang.org/x/sys to v0.44.0
  ([#42](https://github.com/fclairamb/solidping/issues/42))
  ([a245730](https://github.com/fclairamb/solidping/commit/a24573052dfdfd6d02b6db5276ba6ae43e01013f))
* **deps:** update module golang.org/x/sys to v0.45.0
  ([#67](https://github.com/fclairamb/solidping/issues/67))
  ([49c3d90](https://github.com/fclairamb/solidping/commit/49c3d902f7eca083c02437bff813dfd4ae5c7712))
* **deps:** update module golang.org/x/term to v0.43.0
  ([#43](https://github.com/fclairamb/solidping/issues/43))
  ([4a934f1](https://github.com/fclairamb/solidping/commit/4a934f1448e700ed63c06443e34700ecd1baf724))
* **deps:** update module google.golang.org/grpc to v1.81.0
  ([#36](https://github.com/fclairamb/solidping/issues/36))
  ([1be183a](https://github.com/fclairamb/solidping/commit/1be183a4860016fa297ae5dba586868d67bc713b))
* **deps:** update module google.golang.org/grpc to v1.81.1
  ([#55](https://github.com/fclairamb/solidping/issues/55))
  ([6bfac2d](https://github.com/fclairamb/solidping/commit/6bfac2d3e345eff4bf80cacedeff0fe3ac74a36e))
* **webpush:** fix the empty uptime-bar / response-time graph bucket query to read all tiers
  (raw + hour + day) and accumulate correctly
  ([#73](https://github.com/fclairamb/solidping/issues/73))
  ([a976856](https://github.com/fclairamb/solidping/commit/a976856d541d7216e7172486a8cc89cba0a5759d))
* **integrations:** webhook URL key mismatch — migration renames `webhook_url` → `url` in
  `integration_connections.settings` and backfills existing data
  ([#73](https://github.com/fclairamb/solidping/issues/73))
  ([a976856](https://github.com/fclairamb/solidping/commit/a976856d541d7216e7172486a8cc89cba0a5759d))
* **auth:** invite-already-signed-in — gate the "Creating account for…" note on auth state
  ([#73](https://github.com/fclairamb/solidping/issues/73))
  ([a976856](https://github.com/fclairamb/solidping/commit/a976856d541d7216e7172486a8cc89cba0a5759d))
* **integrations:** send email-integration notifications to the configured recipients
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **integrations:** render the webhook URL on the integration edit page
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **auth:** passkey login shows a precise error on RP-ID / domain mismatch
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **auth:** forgot-password link is no longer bounced back to login by the org auth guard
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* **badges:** correct the badge uptime-bar last-segment width
  ([#78](https://github.com/fclairamb/solidping/issues/78))
  ([fe003e4](https://github.com/fclairamb/solidping/commit/fe003e4f86119af8a3e9425949b34966422d1d85))
* status lifecycle improvements and created/running result handling
  ([#5](https://github.com/fclairamb/solidping/issues/5))
  ([fc64c7d](https://github.com/fclairamb/solidping/commit/fc64c7d87c25f2b6be0f9722f46e024b2c64ca1b))
* **status0:** white page header and de-duplicated footer
  ([#48](https://github.com/fclairamb/solidping/issues/48))
  ([77506a7](https://github.com/fclairamb/solidping/commit/77506a7533d9e0fc99ffc6dcaef33f2c21a9ac6a))

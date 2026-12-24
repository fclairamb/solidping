# Native app bridge

The iPhone, iPad and Android apps show the dashboard in a web view. An app can put its own settings in the dashboard's menu, so it needs no bar of its own.

Before the page loads, the app defines `window.solidpingApp` with one function, `postMessage(message: string)`. On Android, `WebViewCompat.addWebMessageListener` gives that shape as is. Only the server's own origin may use it.

| Message | Sent when | What the app does |
|---|---|---|
| `menu-shown` | the sidebar is there, with its "App settings" entry | hides its own settings button |
| `menu-hidden` | the sidebar is gone (login pages) | shows its own settings button |
| `open-settings` | the user chose "App settings" | opens its settings |

- A page load resets the state to `menu-hidden`, without a message. Servers older than this bridge never send `menu-shown`, so the app's own button stays.
- The entry is highlighted, with a dot on the menu button, until it was opened once.
- In an app, the page uses `viewport-fit=cover`: it draws under the home indicator, and `--safe-bottom` (`index.css`) keeps controls off it. The app keeps the page clear of the top and the sides.
- In an app, the dashboard has no link to the paid plans (`useEntitlements` drops `upgradeUrl`): Apple and Google restrict links to a payment outside the app.

Code: `web/dash0/src/lib/native-app.ts`, `web/dash0/src/components/layout/app-settings-link.tsx`.

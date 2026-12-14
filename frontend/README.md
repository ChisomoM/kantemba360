# KaNtemba360 seller dashboard

React 19, TypeScript, Vite, Tailwind and shadcn/ui. Talks to the API in
`../backend`. Colours, fonts and writing rules are in `Design_system.md`.

## Run

The easy way is `make dev` from the repo root. To run it on its own:

```bash
cp .env.example .env.local   # VITE_API_URL, default http://localhost:8080/api/v1
pnpm install
pnpm dev                     # http://localhost:5173
```

`pnpm build` type-checks and builds into `dist/`.

## Layout

```
src/pages/         Login, Signup, ForgotPassword, ResetPassword, Dashboard,
                   Orders, Inbox, Products, WhatsApp, Team, Settings
src/layouts/       DashboardLayout (sidebar on desktop, top bar on phones)
src/components/brand/  Logo, AuthShell, Field
src/components/ui/     shadcn/ui components, themed by src/index.css
src/lib/api/       API client, endpoints and response types
src/lib/context/   AuthProvider and useAuth
```

## Sign-in

A shop owner signs in with their shop link (sent as the `X-Tenant` header),
email and password. The API returns a short access token and a refresh token.
`src/lib/api/client.ts` keeps them, adds the access token to requests, and on
a 401 refreshes once (one refresh at a time, since the API rotates the refresh
token) before retrying.

## Roles

Owners see everything. Staff can move orders on and answer chats in the
Inbox; they see Products, WhatsApp and Team but can't change them, and
Settings is hidden. The API enforces this; the dashboard only hides what
would be refused.

A new team member gets a link to choose a password (the reset-password page,
valid 3 days). The dashboard shows it to the owner so it can be sent over
WhatsApp, since email may not be set up.

# Production image: builds the dashboard and serves it with Caddy, which also
# sends API, webhook and file requests to the api service (deploy/Caddyfile).
FROM node:22-alpine AS build
WORKDIR /app
ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0
RUN corepack enable
COPY package.json pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY . .
# The dashboard and the API share one domain, so a relative address works.
ARG VITE_API_URL=/api/v1
ENV VITE_API_URL=$VITE_API_URL
RUN pnpm build

FROM caddy:2-alpine
COPY --from=build /app/dist /srv

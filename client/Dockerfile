# syntax=docker/dockerfile:1

# --- Build -----------------------------------------------------------------
FROM oven/bun:1 AS build

WORKDIR /app

COPY package.json bun.lock ./
RUN bun install --frozen-lockfile

COPY . .

# The client is served by nginx on the same origin as /api, so a relative base
# URL avoids CORS entirely in production.
ARG PUBLIC_API_BASE_URL=/api/v1
ENV PUBLIC_API_BASE_URL=$PUBLIC_API_BASE_URL

RUN bun run build \
    && bun scripts/csp.mjs dist > /app/csp.conf

# --- Runtime ---------------------------------------------------------------
FROM nginx:1.27-alpine

COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/csp.conf /etc/nginx/snippets/csp.conf
COPY --from=build /app/dist /usr/share/nginx/html

EXPOSE 80

# ---- build stage ----
FROM node:22-alpine AS build
WORKDIR /app

COPY package.json package-lock.json ./
RUN npm ci

COPY . .
RUN npm run build

# ---- runtime stage: static files served by nginx, /api proxied to the server ----
FROM nginx:1.27-alpine AS runtime
COPY nginx.conf /etc/nginx/templates/default.conf.template
COPY --from=build /app/dist /usr/share/nginx/html

# Upstream for /api; overridden in docker-compose.
ENV API_UPSTREAM=http://server:8080
EXPOSE 80

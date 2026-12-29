# The build output is static files, so the builder runs on the build
# machine's own platform (no emulation); only the nginx runtime is per-target.
FROM --platform=$BUILDPLATFORM node:24-alpine AS builder
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY . .
ARG VITE_LM2_LOGIN_URL
ARG VITE_LM2_CALLBACK_PATH
ARG VITE_API_BASE_URL
ARG VITE_STOREFRONT_URL
RUN npm run build

FROM nginx:1.30-alpine
# The base image's packages with every fix published since it was built.
RUN apk upgrade --no-cache
COPY --from=builder /app/dist /usr/share/nginx/html
COPY nginx.conf /etc/nginx/conf.d/default.conf
# Writes config.js from the server's .env at every start (the nginx image runs
# /docker-entrypoint.d/*.sh before nginx). The VITE_* build args above are
# only fallbacks for local builds.
COPY --chmod=755 docker/write-config.sh /docker-entrypoint.d/40-commerceos-config.sh
# nginx runs as its own user, not root (#367): the pid file goes to /tmp,
# and the cache and the config.js written at start belong to nginx. Port 80
# stays: Docker lets any user of a container bind it
# (net.ipv4.ip_unprivileged_port_start=0). The user directive goes: it
# only means something to a root master, and its warning on every nginx -t
# pushed the result out of the image check's output.
RUN sed -i -e '/^user /d' -e 's|^pid .*|pid /tmp/nginx.pid;|' /etc/nginx/nginx.conf \
 && touch /usr/share/nginx/html/config.js \
 && chown -R nginx:nginx /var/cache/nginx /usr/share/nginx/html/config.js
USER nginx
EXPOSE 80
# 127.0.0.1, not localhost: nginx listens on IPv4 only, and localhost may
# be ::1. Traefik routes only to a healthy container, so a new one is
# checked every 2s until it answers, then every 30s.
HEALTHCHECK --interval=30s --timeout=3s --start-period=20s --start-interval=2s --retries=3 \
  CMD wget -q --spider http://127.0.0.1/ || exit 1
CMD ["nginx", "-g", "daemon off;"]

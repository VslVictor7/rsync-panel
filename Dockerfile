FROM golang:1.27.4-alpine AS backend
RUN apk add --no-cache gcc musl-dev
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=1 go build -trimpath -tags sqlite_omit_load_extension \
    -ldflags="-s -w -linkmode external -extldflags -static" -o /server ./cmd/server \
    && /server -openapi > openapi.json

FROM node:24-alpine AS frontend
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
COPY --from=backend /src/backend/openapi.json /src/backend/openapi.json
RUN npm run generate && npm run build

FROM alpine:3.24 AS rsync
RUN set -eu; \
    apk add --no-cache rsync; \
    ldd /usr/bin/rsync > /tmp/rsync-libs; \
    for file in /usr/bin/rsync $(awk '/=> \// { print $3 } /^[[:space:]]*\// { print $1 }' /tmp/rsync-libs); do \
        mkdir -p "/runtime${file%/*}"; \
        cp -L "$file" "/runtime$file"; \
    done

FROM scratch
COPY --from=rsync /runtime/ /
COPY --from=backend /server /app/server
COPY --from=frontend /src/frontend/dist /app/web
ENV PATH=/usr/bin HTTP_ADDR=:8080 WEB_DIR=/app/web
USER 1000:1000
EXPOSE 8080
ENTRYPOINT ["/app/server"]

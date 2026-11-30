# syntax=docker/dockerfile:1

# Stage 1: build the CSS + vendor browser assets
FROM node:24-alpine AS assets
WORKDIR /src
COPY package.json package-lock.json ./
RUN npm ci
COPY scripts ./scripts
RUN npm run vendor && npm run build:css

# Stage 2: build the static Go binary (assets embedded)
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=assets /src/internal/server/web/assets/app.min.css internal/server/web/assets/app.min.css
COPY --from=assets /src/internal/server/web/assets/vendor internal/server/web/assets/vendor
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/wobin-server ./cmd/wobin-server

# Stage 3: minimal runtime image
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/wobin-server /wobin-server
EXPOSE 8080
ENTRYPOINT ["/wobin-server"]

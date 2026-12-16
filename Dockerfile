# syntax=docker/dockerfile:1
# Build tiga tahap: frontend (Node) -> binary monolith (Go) -> image minimal tanpa shell.
# Prasyarat: backend/go.sum ikut di-commit. Jalankan `make tidy` lagi setiap kali dependency Go berubah.

FROM node:22-alpine AS web
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

FROM golang:1.24-alpine AS api
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download && go mod verify
COPY backend/ ./
RUN rm -rf internal/webui/dist
COPY --from=web /src/frontend/dist ./internal/webui/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ztix ./cmd/ztix

# distroless/static: tanpa shell dan package manager, berjalan sebagai user non-root.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=api /out/ztix /ztix
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/ztix"]
CMD ["serve"]

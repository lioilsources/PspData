# Static linux/amd64 binary with the web site embedded; no shell in the final image.
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.26-alpine AS go
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/build/site ./web/build/site
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /psp ./cmd/psp

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=go /psp /psp
ENV PSP_DATA=/data PSP_ADDR=:8080
EXPOSE 8080
ENTRYPOINT ["/psp", "serve"]
CMD ["--daily-at", "03:15"]

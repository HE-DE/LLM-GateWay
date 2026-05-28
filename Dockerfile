FROM golang:1.25-alpine AS go-builder
WORKDIR /app
ARG GOPROXY=https://goproxy.cn,direct
ENV GOPROXY=$GOPROXY
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /gateway ./cmd/gateway
RUN CGO_ENABLED=0 go build -o /control ./cmd/control
RUN CGO_ENABLED=0 go build -o /worker ./cmd/worker
RUN CGO_ENABLED=0 go build -o /migrate ./cmd/migrate
RUN CGO_ENABLED=0 go build -o /mockprovider ./cmd/mockprovider

FROM node:22-alpine AS web-builder
WORKDIR /app/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=go-builder /gateway /usr/local/bin/gateway
COPY --from=go-builder /control /usr/local/bin/control
COPY --from=go-builder /worker /usr/local/bin/worker
COPY --from=go-builder /migrate /usr/local/bin/migrate
COPY --from=go-builder /mockprovider /usr/local/bin/mockprovider
COPY migrations /app/migrations
COPY --from=web-builder /app/web/dist /app/web/dist
ENTRYPOINT ["/usr/local/bin/gateway"]

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/tg-bridge .

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /data
COPY --from=build /out/tg-bridge /usr/local/bin/tg-bridge
ENV TG_SESSION_FILE=/data/.tg-session.json
ENV TG_STATE_FILE=/data/.tg-state.json
ENTRYPOINT ["/usr/local/bin/tg-bridge"]

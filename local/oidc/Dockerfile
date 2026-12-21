FROM golang:1.24-alpine AS build
WORKDIR /src
COPY main.go ./
RUN go mod init github.com/nuonco/nuon/bins/nuon-local/oidc && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /nuon-local-oidc .

FROM scratch
COPY --from=build /nuon-local-oidc /nuon-local-oidc
EXPOSE 5556
ENTRYPOINT ["/nuon-local-oidc"]

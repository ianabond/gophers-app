FROM golang:1.22-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -o auth-server .

FROM alpine:3.20

WORKDIR /app
COPY --from=build /src/auth-server .

EXPOSE 8081

CMD ["./auth-server"]

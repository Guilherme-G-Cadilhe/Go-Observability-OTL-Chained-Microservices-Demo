FROM golang:latest as builder
WORKDIR /app
COPY . . 

# Constrói o executável Go
# O executável 'ms' será gerado em /app/ms
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build --ldflags="-w -s" -o ms cmd/microservice/main.go

FROM alpine:latest
WORKDIR /app # Define o diretório de trabalho para /app no estágio final
COPY --from=builder /app/ms /app/ms 

# COPIAR A PASTA DE TEMPLATES do local correto no estágio builder para o local esperado no estágio final
COPY --from=builder /app/internal/web/template /app/template 

# Expor a porta que a aplicação Go escuta (para documentação, embora o Docker Compose já faça o mapeamento)
EXPOSE 8080 


CMD ["/app/ms"]

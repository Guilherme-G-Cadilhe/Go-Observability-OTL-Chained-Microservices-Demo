package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/Guilherme-G-Cadilhe/Go-Observability-OTL-Chained-Microservices-Demo/internal/web"
	"github.com/spf13/viper"

	"google.golang.org/grpc"                      // Biblioteca para comunicação gRPC.
	"google.golang.org/grpc/credentials/insecure" // Credenciais inseguras para gRPC (usado em ambiente local/desenvolvimento).

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation" // Pacote para propagação de contexto de traces.
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.21.0" // Convenções semânticas para atributos de traces e métricas.
)

// initProvider configura o provedor de traces do OpenTelemetry.
// Ele estabelece a conexão com o coletor OpenTelemetry e define como os traces serão exportados.
func initProvider(serviceName, collectorURL string) (func(context.Context) error, error) {
	ctx := context.Background()

	// Cria um recurso OpenTelemetry, que descreve a entidade que está gerando a telemetria (nosso serviço).
	// semconv.ServiceName define o nome do serviço, essencial para identificar os traces no Jaeger/Zipkin.
	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceName(serviceName), // Define o nome do serviço (ex: "microservice-demo").
		),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create resource: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()

	// Estabelece uma conexão gRPC com o coletor OpenTelemetry.
	// collectorURL é o endereço do coletor (ex: "otel-collector:4317").
	// grpc.WithTransportCredentials(insecure.NewCredentials()) desabilita TLS, adequado para ambiente local Docker.
	// grpc.WithBlock() faz com que o DialContext bloqueie até que a conexão seja estabelecida ou falhe.
	conn, err := grpc.DialContext(ctx, collectorURL,
		grpc.WithTransportCredentials(insecure.NewCredentials()), // Usa credenciais inseguras (sem TLS).
		grpc.WithBlock(),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create gRPC connection to collector: %w", err)
	}

	// Cria um exportador de traces OTLP gRPC, que usará a conexão gRPC estabelecida.
	// Este exportador é responsável por enviar os spans para o coletor.
	traceExporter, err := otlptracegrpc.New(ctx, otlptracegrpc.WithGRPCConn(conn))
	if err != nil {
		return nil, fmt.Errorf("failed to create trace exporter: %w", err)
	}

	// Cria um processador de spans em lote (BatchSpanProcessor).
	// Ele agrupa vários spans e os envia em um único lote para o exportador,
	// o que é mais eficiente e reduz o overhead de rede.
	bsp := sdktrace.NewBatchSpanProcessor(traceExporter)

	// Cria um novo TracerProvider, que é a fábrica de Tracers.
	tracerProvider := sdktrace.NewTracerProvider(
		sdktrace.WithSampler(sdktrace.AlwaysSample()), // configura para amostrar todos os traces.
		sdktrace.WithResource(res),                    // associa o recurso criado (nome do serviço) ao provedor.
		sdktrace.WithSpanProcessor(bsp),               // Usa o processador de spans em lote.
	)
	// Define o TracerProvider global para a aplicação.
	// Isso permite que qualquer parte do código obtenha um Tracer usando otel.Tracer().
	otel.SetTracerProvider(tracerProvider)

	// Configura o propagador de contexto global.
	// propagation.TraceContext{} é o propagador padrão que usa os cabeçalhos 'traceparent' e 'tracestate'
	// para propagar o contexto de trace entre serviços via HTTP. ESSENCIAL para tracing distribuído.
	otel.SetTextMapPropagator(propagation.TraceContext{})

	// Retorna a função de shutdown do TracerProvider, que deve ser chamada ao encerrar a aplicação
	// para garantir que todos os traces pendentes sejam exportados.
	return tracerProvider.Shutdown, nil
}

// load env vars cfg
func init() {

	// 	// As variáveis de ambiente são definidas no docker-compose.yaml (ex: OTEL_SERVICE_NAME).
	viper.AutomaticEnv()
	// viper.SetDefault("TITLE", "Microservice Demo")
	// viper.SetDefault("BACKGROUND_COLOR", "green")
	// viper.SetDefault("RESPONSE_TIME", 1000)
	// viper.SetDefault("EXTERNAL_CALL_URL", "http://google.com")
	// viper.SetDefault("EXTERNAL_CALL_METHOD", "GET")
	// viper.SetDefault("REQUEST_NAME_OTEL", "microservice-demo")
	// viper.SetDefault("OTEL_SERVICE_NAME", "microservice-demo")
	// viper.SetDefault("OTEL_EXPORTER_OTLP_ENDPOINT", "localhost:4317")
	// viper.SetDefault("HTTP_PORT", ":8080")
}

func main() {
	// Cria um canal para receber sinais do sistema operacional (ex: CTRL+C).
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt) // Registra para receber o sinal de interrupção.

	// Cria um contexto que será cancelado quando um sinal de interrupção for recebido.
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	// Inicializa o provedor OpenTelemetry usando as variáveis de ambiente.
	shutdown, err := initProvider(viper.GetString("OTEL_SERVICE_NAME"), viper.GetString("OTEL_EXPORTER_OTLP_ENDPOINT"))
	if err != nil {
		log.Fatal(err)
	}
	// Garante que a função de shutdown do OTel seja chamada ao final da execução da main.
	// Isso é crucial para que todos os traces pendentes sejam enviados antes da aplicação encerrar.
	defer func() {
		if err := shutdown(ctx); err != nil {
			log.Fatal("failed to shutdown TracerProvider: %w", err)
		}
	}()

	// Obtém uma instância do Tracer a partir do provedor global.
	// O nome "microservice-tracer" é usado para identificar o Tracer.
	tracer := otel.Tracer("microservice-tracer")

	// Esta estrutura será passada para o handler HTTP para renderizar a página e configurar a lógica.
	templateData := &web.TemplateData{
		Title:              viper.GetString("TITLE"),
		BackgroundColor:    viper.GetString("BACKGROUND_COLOR"),
		ResponseTime:       time.Duration(viper.GetInt("RESPONSE_TIME")),
		ExternalCallURL:    viper.GetString("EXTERNAL_CALL_URL"),
		ExternalCallMethod: viper.GetString("EXTERNAL_CALL_METHOD"),
		RequestNameOTEL:    viper.GetString("REQUEST_NAME_OTEL"),
		OTELTracer:         tracer,
	}

	// Cria uma nova instância do servidor web e configura suas rotas.
	server := web.NewServer(templateData)
	router := server.CreateServer()

	go func() {
		log.Println("Starting server on port", viper.GetString("HTTP_PORT"))
		if err := http.ListenAndServe(viper.GetString("HTTP_PORT"), router); err != nil {
			log.Fatal(err)
		}
	}()

	// Bloqueia a execução da função main até que um sinal de interrupção seja recebido
	// ou o contexto seja cancelado por outro motivo.
	select {
	case <-sigCh:
		log.Println("Shutting down gracefully, CTRL+C pressed...")
	case <-ctx.Done():
		log.Println("Shutting down due to other reason...")
	}

	// Cria um contexto com timeout para o graceful shutdown do servidor.
	// Isso dá um tempo limite para que as requisições em andamento sejam finalizadas.
	_, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
}

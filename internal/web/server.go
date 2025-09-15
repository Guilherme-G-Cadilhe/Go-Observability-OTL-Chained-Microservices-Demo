package web

import (
	"embed"
	"fmt"
	"io"
	"net/http"
	"text/template"
	"time"

	"github.com/go-chi/chi/middleware"
	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// templateContent é uma variável que contém todos os arquivos do diretório 'template'
// embutidos no binário da aplicação. Isso permite que a aplicação sirva arquivos estáticos
// sem depender de um sistema de arquivos externo.
//
//go:embed template/*
var templateContent embed.FS

type Webserver struct {
	TemplateData *TemplateData
}

// NewServer creates a new server instance
func NewServer(templateData *TemplateData) *Webserver {
	return &Webserver{
		TemplateData: templateData,
	}
}

// createServer creates a new server instance with go chi router
func (we *Webserver) CreateServer() *chi.Mux {
	router := chi.NewRouter()

	// Adiciona middlewares comuns para o roteador.
	router.Use(middleware.RequestID)                 // Adiciona um ID único a cada requisição.
	router.Use(middleware.RealIP)                    // Tenta extrair o IP real do cliente.
	router.Use(middleware.Recoverer)                 // Recupera de panics para evitar que o servidor caia.
	router.Use(middleware.Logger)                    // Loga detalhes de cada requisição.
	router.Use(middleware.Timeout(60 * time.Second)) // Define um timeout para as requisições.

	// Rota para expor métricas no formato Prometheus.
	// O Prometheus será configurado para "raspar" (scrape) este endpoint.
	router.Handle("/metrics", promhttp.Handler())
	router.Get("/", we.HandleRequest)
	return router
}

type TemplateData struct {
	Title              string
	BackgroundColor    string
	ResponseTime       time.Duration
	ExternalCallMethod string
	ExternalCallURL    string
	Content            string
	RequestNameOTEL    string
	OTELTracer         trace.Tracer
}

func (h *Webserver) HandleRequest(w http.ResponseWriter, r *http.Request) {
	// Extrai o contexto de trace dos cabeçalhos da requisição HTTP de entrada.
	// Isso é crucial para a propagação de contexto em sistemas distribuídos,
	// permitindo que os traces sejam correlacionados entre os serviços.
	carrier := propagation.HeaderCarrier(r.Header)
	ctx := r.Context()
	ctx = otel.GetTextMapPropagator().Extract(ctx, carrier) // Extrai o contexto de trace do cabeçalho 'traceparent'.

	// Inicia um novo span OpenTelemetry para a requisição atual.
	// Um span representa uma operação dentro de um trace.
	// O contexto 'ctx' agora contém o contexto de trace extraído, garantindo que este span seja filho do span anterior.
	ctx, spanInicial := h.TemplateData.OTELTracer.Start(ctx, "SPAN_INICIAL"+h.TemplateData.RequestNameOTEL)
	time.Sleep(time.Second) // Simula um tempo de processamento inicial.
	defer spanInicial.End()

	// Inicia um novo span para a chamada externa (se houver).
	// Este span será aninhado dentro do spanInicial.
	ctx, spanFinal := h.TemplateData.OTELTracer.Start(ctx, "CHAMADA_EXTERNA"+h.TemplateData.RequestNameOTEL)
	defer spanFinal.End()

	// Simula um tempo de resposta adicional, conforme configurado nas variáveis de ambiente.
	time.Sleep(time.Millisecond * h.TemplateData.ResponseTime)

	// Verifica se há uma URL de chamada externa configurada.
	if h.TemplateData.ExternalCallURL != "" {
		var req *http.Request
		var err error

		// Cria uma nova requisição HTTP com o método e URL configurados.
		// É crucial passar o 'ctx' atual (que contém o contexto de trace) para http.NewRequestWithContext.
		// Isso garante que o contexto de trace seja propagado para a requisição HTTP de saída.
		if h.TemplateData.ExternalCallMethod == "GET" {
			req, err = http.NewRequestWithContext(ctx, "GET", h.TemplateData.ExternalCallURL, nil)
		} else if h.TemplateData.ExternalCallMethod == "POST" {
			req, err = http.NewRequestWithContext(ctx, "POST", h.TemplateData.ExternalCallURL, nil)
		} else {
			http.Error(w, "Invalid ExternalCallMethod", http.StatusInternalServerError)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		// Injeta o contexto de trace atual nos cabeçalhos da requisição HTTP de saída.
		// Isso adiciona o cabeçalho 'traceparent' (e 'tracestate') à requisição,
		// permitindo que o serviço chamado continue o trace. ESSENCIAL para tracing distribuído.
		otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(req.Header))

		// Executa a requisição HTTP para o serviço externo.
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer resp.Body.Close()
		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		h.TemplateData.Content = string(bodyBytes)
	}

	// template.Must() garante que a aplicação falhe se o template não puder ser carregado.
	tpl := template.Must(template.New("index.html").ParseFS(templateContent, "template/index.html"))

	// Executa o template, passando os dados dinâmicos (h.TemplateData) e escrevendo a saída na resposta HTTP.
	err := tpl.Execute(w, h.TemplateData)
	if err != nil {
		http.Error(w, fmt.Sprintf("Error executing template: %v", err), http.StatusInternalServerError)
		return
	}
}

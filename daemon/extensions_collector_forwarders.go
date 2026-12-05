package daemon

import (
	"context"

	"github.com/containerd/log"
	"github.com/moby/buildkit/util/tracing/detect"
	"github.com/moby/buildkit/util/tracing/transform"
	"github.com/moby/extensions"
	otelmetricscollector "github.com/moby/moby/extpoints/otel/collector/metrics/v0"
	oteltracecollector "github.com/moby/moby/extpoints/otel/collector/trace/v0"
	"github.com/moby/moby/v2/daemon/internal/otlp/otlptrace"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	metricspb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	tracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"
)

func (daemon *Daemon) exposeTracerForwarder(ctx context.Context, gs grpc.ServiceRegistrar) {
	providers, err := oteltracecollector.Point.All(daemon.extensionHost)
	if err != nil {
		log.G(ctx).WithError(err).Warn("in-process otel trace forwarder extension could not retrieve extension providers")
		// Continue anyway since providers will be an empty slice and we need to run
		// the grpc endpoint anyway.
	}

	if client, err := otlptrace.NewClientFromEnv(ctx); err != nil {
		log.G(ctx).WithError(err).Error("Failed to create trace client from environment for trace forwarder")
	} else if client != nil {
		providers = append(providers, extensions.TypedProvider[oteltracecollector.TraceServiceClient]{
			Impl: &traceSpanExporterForwarder{client: client},
		})
	}

	if detect.Recorder != nil {

	}
	if exp, err := detect.NewSpanExporter(ctx); err != nil {
	} else {
	}
	tracepb.RegisterTraceServiceServer(gs, &traceForwarderService{providers: providers})
}

func (daemon *Daemon) exposeMetricsForwarder(ctx context.Context, gs grpc.ServiceRegistrar) {
	providers, err := otelmetricscollector.Point.All(daemon.extensionHost)
	if err != nil {
		log.G(ctx).WithError(err).Warn("in-process otel metrics forwarder extension could not retrieve extension providers")
		// Continue anyway since providers will be an empty slice and we need to run
		// the grpc endpoint anyway.
	}
	metricspb.RegisterMetricsServiceServer(gs, &metricsForwarderService{providers: providers})
}

type traceForwarderService struct {
	tracepb.UnimplementedTraceServiceServer
	providers []extensions.TypedProvider[oteltracecollector.TraceServiceClient]
	forwarder *traceSpanExporterForwarder
}

func (s *traceForwarderService) Export(ctx context.Context, req *tracepb.ExportTraceServiceRequest) (*tracepb.ExportTraceServiceResponse, error) {
	var eg errgroup.Group
	for _, provider := range s.providers {
		eg.Go(func() error {
			_, err := provider.Impl.ExportTraces(ctx, req)
			return err
		})
	}

	if err := eg.Wait(); err != nil {
		return nil, err
	}
	return &tracepb.ExportTraceServiceResponse{}, nil
}

func (s *traceForwarderService) Start(ctx context.Context) error {
	if s.forwarder != nil {
		if err := s.forwarder.Start(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (s *traceForwarderService) Stop(ctx context.Context) error {
	if s.forwarder != nil {
		if err := s.forwarder.Stop(ctx); err != nil {
			return err
		}
	}
	return nil
}

type metricsForwarderService struct {
	metricspb.UnimplementedMetricsServiceServer
	providers []extensions.TypedProvider[otelmetricscollector.MetricsServiceClient]
}

func (s *metricsForwarderService) Export(ctx context.Context, req *metricspb.ExportMetricsServiceRequest) (*metricspb.ExportMetricsServiceResponse, error) {
	var eg errgroup.Group
	for _, provider := range s.providers {
		eg.Go(func() error {
			_, err := provider.Impl.ExportMetrics(ctx, req)
			return err
		})
	}

	if err := eg.Wait(); err != nil {
		return nil, err
	}
	return &metricspb.ExportMetricsServiceResponse{}, nil
}

type traceSpanExporterForwarder struct {
	exporter sdktrace.SpanExporter
}

func (fwd *traceSpanExporterForwarder) ExportTraces(ctx context.Context, req *tracepb.ExportTraceServiceRequest) (*tracepb.ExportTraceServiceResponse, error) {
	transform.Spans(req.ResourceSpans)
	if err := fwd.exporter.UploadTraces(ctx, req.ResourceSpans); err != nil {
		return nil, err
	}
	return &tracepb.ExportTraceServiceResponse{}, nil
}

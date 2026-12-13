// Локальный приёмник OTLP/gRPC: сохраняет настоящие spans, без внешнего сервиса.
package main

import (
	"context"
	"flag"
	collect "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/encoding/protojson"
	"net"
	"os"
	"sync"
)

type receiver struct {
	collect.UnimplementedTraceServiceServer
	mu   sync.Mutex
	file *os.File
}

func (r *receiver) Export(_ context.Context, req *collect.ExportTraceServiceRequest) (*collect.ExportTraceServiceResponse, error) {
	b, err := protojson.Marshal(req)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err = r.file.Write(append(b, '\n'))
	return &collect.ExportTraceServiceResponse{}, err
}
func main() {
	out := flag.String("out", "traces.ndjson", "файл OTLP JSON")
	flag.Parse()
	f, err := os.Create(*out)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	l, err := net.Listen("tcp", "127.0.0.1:14317")
	if err != nil {
		panic(err)
	}
	server := grpc.NewServer()
	collect.RegisterTraceServiceServer(server, &receiver{file: f})
	if err := server.Serve(l); err != nil {
		panic(err)
	}
}

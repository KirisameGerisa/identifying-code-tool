package main

import (
	"flag"
	"log"
	"os"

	"github.com/dominikbraun/graph/agent"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
	storePath := flag.String("store", "agent-data/store.json", "JSON artifact store path")
	searchURL := flag.String("search-url", "", "optional OpenAlex-compatible literature API endpoint")
	projectDir := flag.String("project", "", "source directory for reuse/copy tools; defaults to repository root")
	flag.Parse()
	if *searchURL != "" {
		_ = os.Setenv("GRAPH_AGENT_SEARCH_URL", *searchURL)
	}
	service, err := agent.New(agent.Config{StorePath: *storePath, ProjectDir: *projectDir})
	if err != nil {
		log.Fatalf("create graph agent: %v", err)
	}
	log.Printf("graph agent listening on http://%s", *addr)
	if err := service.ListenAndServe(*addr); err != nil {
		log.Fatal(err)
	}
}

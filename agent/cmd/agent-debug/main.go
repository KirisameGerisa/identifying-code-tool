// Command agent-debug is an isolated debugging profile. It never uses the
// production agent-data store; all artifacts go under .debug-agent/.
package main

import (
	"flag"
	"log"
	"os"

	"github.com/dominikbraun/graph/agent"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:18081", "HTTP listen address")
	storePath := flag.String("store", ".debug-agent/store.json", "isolated debug artifact store")
	modelName := flag.String("model", "gpt-5.6-sol", "debug model name")
	modelURL := flag.String("model-url", os.Getenv("GRAPH_AGENT_MODEL_URL"), "OpenAI-compatible chat-completions base URL; omit for offline local planner")
	wireAPI := flag.String("wire-api", os.Getenv("GRAPH_AGENT_WIRE_API"), "responses or chat/completions")
	projectDir := flag.String("project", "", "source directory for reuse/copy tools; defaults to repository root")
	flag.Parse()
	cfg := agent.Config{StorePath: *storePath, Profile: "isolated-debug", ProjectDir: *projectDir}
	if *modelURL != "" {
		cfg.Model = &agent.ModelConfig{URL: *modelURL, Model: *modelName, APIKey: os.Getenv("GRAPH_AGENT_API_KEY"), WireAPI: *wireAPI}
	}
	service, err := agent.New(cfg)
	if err != nil {
		log.Fatalf("create isolated debug agent: %v", err)
	}
	log.Printf("isolated debug agent model=%s store=%s listening on http://%s", *modelName, *storePath, *addr)
	if err := service.ListenAndServe(*addr); err != nil {
		log.Fatal(err)
	}
}

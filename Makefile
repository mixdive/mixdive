.PHONY: build web run demo test docker

build: web ## Build the web app and the Go binary
	go build -o mixdive .

web: ## Build the React app into web/dist (embedded by go build)
	cd web && npm install && npm run build

run: ## Run the server (expects MongoDB at MONGODB_URI or localhost:27017)
	go run .

demo: ## Run the server in demo mode: a sample company in the mixdive-demo database
	IS_DEMO=1 go run .

test: ## Run Go tests
	go vet ./...
	go test ./...

docker: ## Build the Docker image
	docker build -t mixdive/mixdive:dev .

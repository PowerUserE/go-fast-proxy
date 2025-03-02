# fast-proxy
CSU33032 Project 1 - Web Proxy Server


dir:
└── go-fast-proxy
    ├── README.md
    ├── cmd
    │   └── proxy
    │       └── main.go
    ├── console
    │   ├── console.go
    │   └── metrics.go
    ├── go.mod
    ├── go.sum
    ├── internal
    │   ├── blocklist
    │   │   ├── blocklist.go
    │   │   └── blocklist_test.go
    │   ├── cache
    │   │   ├── cache.go
    │   │   └── cache_test.go
    │   └── handler
    │       ├── proxy_handler.go
    │       └── tunnel.go
    ├── proxy
    └── utils
        └── logger.go
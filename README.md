![Inference Manager Banner](./snap/gui/inference-manager-banner.png)

# Inference Manager
[![inference](https://snapcraft.io/inference/badge.svg)](https://snapcraft.io/inference)

Discover, install and connect to inference models on Ubuntu, all from one place.

Inference Manager brings provider management and model access together.
Use the command line to manage [inference snaps](https://documentation.ubuntu.com/inference-snaps), and connect your applications to a single endpoint that routes requests to the providers running on your machine.

Inference Manager allows you to:
* Discover available inference providers and inspect their models and engines.
* Install and remove inference snaps from the command line.
* List models available through the inference proxy.
* Check service status and provider health.
* Send inference requests through a single local endpoint.

## Get started

Install Inference Manager:
```console
sudo snap install inference
```

Find local providers:
```console
$ inference find gemma
NAME               CAPABILITIES                 
gemma3             text, vision                 
gemma4             text, thinking, tools, vision
nemotron-3-5-bolt  text, thinking, tools, vision
```

Install a provider:
```console
$ inference install gemma4
Installed gemma4
```

Use `--name` to choose the name Inference Manager uses for the provider. It appears in `inference providers` and `inference status`, and prefixes the model IDs, for example `work-gemma/gemma4-e4b`. Names can contain lower case letters, numbers, dots and hyphens:
```console
$ inference install gemma4 --name work-gemma
Installed work-gemma (gemma4 snap)
```

List models:
```console
$ inference models
PROVIDER    MODEL     
clef-flash  clef-flash-9b
gemma4      gemma4-e4b
```

Point your agents at the unified proxy endpoint:
```console
$ curl -X POST http://localhost:8400/v1/chat/completions -H "Content-Type: application/json" -d '{
    "model": "gemma4/gemma4-e4b",
    "messages": [
      {
        "role": "user",
        "content": "What is the capital of France?"
      }
    ],
    "temperature": 0.7,
    "max_tokens": 100
  }'
{"choices":[{"finish_reason":"stop","index":0,"message":{"role":"assistant","content":"The capital of France is **Paris**."}}],...}
```

See available optimizations:
```console
$ inference info gemma4
gemma4 [snap] - enabled ✓

API: http://127.0.0.1:8400/v1 (proxy)
     └── http://localhost:8336/v1 (upstream)

ENGINE         gemma4-e2b  gemma4-e4b  gemma4-12b  gemma4-26b-a4b 
amd-gpu        ✓           ✓           ✓           ✓              
cpu            ✓           ✓           ✓           ✓              
intel-cpu                  ✓                                      
intel-gpu                  ✓                                      
intel-onemkl   ✓           ✓           ✓           ✓              
nvidia-gpu     ✓           ✓           ✓           ✓          
```

### API authentication

By default, the proxy accepts unauthenticated connections.
To require an API key, sent by clients as `Authorization: Bearer <key>`:

```console
sudo snap set inference http.auth=true
```

The key is generated automatically on first start and stored in the root-only file `/var/snap/inference/common/api-key.txt`.
Read it with `sudo cat /var/snap/inference/common/api-key.txt`.
To use your own key or rotate it, edit or delete that file.
After editing or deleting the file, run `sudo snap restart inference` to load the updated key or generate a replacement.
Use it in the "API key" field of OpenAI-compatible clients.

To disable authentication:

```console
sudo snap set inference http.auth=false
```

### Configure browser access

Browsers may only use the proxy from origins listed in `http.cors-allowed-origins`. There is no built-in fallback, so an empty list allows no browser origins. By default, the list contains the localhost origins.

> [!WARNING]
> Allowing other websites to use the proxy is a security risk: if the proxy has credentials configured for upstream inference providers, a malicious website could make requests that consume your tokens and incur charges. Only add origins you trust.

The setting is a comma-separated list of origins or patterns. An entry without a scheme (for example `chat.example.com`) matches that host on any scheme and port.

The `*` wildcard matches one or more characters, but never `/` or `@`. Unlike a typical glob, it cannot match an empty string.

To allow additional origins, include the defaults as well:

```console
sudo snap set inference http.cors-allowed-origins="localhost,*.localhost,127.0.0.1,[::1],https://chat.example.com,https://*.apps.example.com"
```

To restore the default:

```console
sudo snap set inference http.cors-allowed-origins="localhost,*.localhost,127.0.0.1,[::1]"
```

## Local development

Build and install the snap:
```shell
snapcraft pack -v
sudo snap install --dangerous ./inference_*.snap
```

The snap needs extra access to manage inference snaps.
Manually connect the `snapd-control` interface:
```shell
sudo snap connect inference:snapd-control
```

### Build and run with Go

Download the snap catalog and point the CLI at it with `INFERENCE_SNAPS_CATALOG`:

```shell
curl -LO https://canonical.github.io/inference-snaps-admin/onboarded-snaps.json
export INFERENCE_SNAPS_CATALOG="$PWD/onboarded-snaps.json"
export INFERENCE_STORAGE_FILE="$PWD/storage.json"
```

Build and run:
```shell
go run ./cmd/inference -h
```

Run the test suite:
```shell
go test ./...
```

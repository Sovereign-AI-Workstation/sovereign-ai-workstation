---
aliases:
  - Setting up Architecture as Code
date created: Sunday, August 30th 2026, 8:21:32 am
date modified: Sunday, August 30th 2026, 8:21:41 am
linter-yaml-title-alias: Setting up Architecture as Code
tags: []
title: Setting up Architecture as Code
---

# Setting up Architecture as Code

## How to View Diagrams with Structurizr

### Running Structurizr Lite for Adhoc Diagrams Rendering

To open a interactive view of the existing workspace.dsl run the following docker container, and open [http://localhost:8080](http://localhost:8080) in a browser.

```bash
docker container run --name structurizr-lite -itd --rm -p 8080:8080 -v .:/usr/local/structurizr structurizr/lite
```

"`.`" is where your workspace.dsl is located.

### Setting up a Structurizr On-premise Server

For setting up a Structurizr on-premise server using docker-compose run the following docker commands.

Generate API key and password for Structurizr.

```bash
STRUCTURIZR_API_KEY=$(docker container run --rm docker.io/httpd:latest htpasswd -bnBC 10 "" apiKey | tr -d ':\n' )
STRUCTURIZR_ADMIN=$(docker container run --rm docker.io/httpd:latest htpasswd -bnBC 10 structurizr structurizr )
```

Create configuration files for Structurizr.

````bash
sudo mkdir /opt/structurizr
cat <<EOF | sudo tee /opt/structurizr/structurizr.properties
structurizr.authentication=file
structurizr.apiKey=$STRUCTURIZR_API_KEY
structurizr.admin=structurizr
structurizr.feature.ui.dslEditor=true
structurizr.feature.ui.workspaceUsers=true
structurizr.feature.ui.workspaceSettings=true
EOF
cat <<EOF | sudo tee /opt/structurizr/structurizr.users
$STRUCTURIZR_ADMIN
EOF
sudo chmod 0600 /opt/structurizr/structurizr.properties /opt/structurizr/structurizr.users

Create docker-compose file for and start Structurizr.

```bash
cat <<EOF | sudo tee /opt/structurizr/docker-compose.yaml
version: "3.8"
services:
  structurizr:
    image: docker.io/structurizr/onpremises:latest
    container_name: structurizr
    restart: unless-stopped
    ports:
      - 8080:8080/tcp
    volumes:
      - type: volume
        source: index
        target: /usr/local/structurizr
        volume:
          nocopy: true
      - type: bind
        source: /opt/structurizr/structurizr.users
        target: /usr/local/structurizr/structurizr.users
        read_only: true
      - type: bind
        source: /opt/structurizr/structurizr.properties
        target: /usr/local/structurizr/structurizr.properties
        read_only: true
    environment:
      STRUCTURIZR_DATA_DIRECTORY: "/usr/local/structurizr"

volumes:
  index:
    driver: local
EOF
(cd /opt/structurizr && docker-compose up --detach)
````

Get list of workspaces in Structurizr.

```bash
curl --header "X-Authorization: apiKey" http://localhost:8080/api/workspace
```

Create your first workspace

```bash
curl --silent --request POST --header "X-Authorization: apiKey" http://localhost:8080/api/workspace > my_first_structurizr_project.json
```

## Structurizr CLI Installation

Download the [Structurizr CLI](https://github.com/structurizr/cli/releases/latest) to import the workspace. As of writing the latest release is 1.33.1.

```bash
wget --continue https://github.com/structurizr/cli/releases/download/v1.33.1/structurizr-cli-1.33.1.zip
sudo mkdir /opt/structurizr-cli
sudo unzip -o structurizr-cli-1.33.1.zip -d /opt/structurizr-cli
cat <<EOF | sudo tee /etc/profile.d/structurizr-cli.sh
export PATH=\${PATH}:/opt/structurizr-cli
EOF
source /etc/profile.d/structurizr-cli.sh
```

## Uploading Existing Workspace to Structurizr On-premise Server

Extract the details of the workspace JSON from before

```bash
WORKSPACE_ID=$(cat my_first_structurizr_project.json | jq '.id')
WORKSPACE_API_KEY=$(cat my_first_structurizr_project.json | jq '.apiKey')
WORKSPACE_API_SECRET=$(cat my_first_structurizr_project.json | jq '.apiSecret')
```

Push the workspace to the on-premise server

```bash
/opt/structurizr-cli/structurizr.sh push \
  --workspaceId $WORKSPACE_ID \
  --apiKey $WORKSPACE_API_KEY \
  --apiSecret $WORKSPACE_API_SECRET \
  --structurizrApiUrl http://localhost:8080/api \
  --workspace <full or relative path to directory of workspace.dsl>
```

## Managing Architecture Decision Records with ADR Tools

Download and install ADR tools.

```bash
wget --continue https://github.com/npryce/adr-tools/archive/refs/tags/3.0.0.tar.gz
sudo tar -xzf 3.0.0.tar.gz -C /opt
sudo cp /opt/adr-tools-3.0.0/autocomplete/adr /etc/bash_completion.d/
cat <<EOF | sudo tee /etc/profile.d/adr.sh
export PATH=\${PATH}:/opt/adr-tools-3.0.0/src
EOF
source /etc/profile.d/adr.sh
```

Initialize the ADR repository.

```bash
adr init <full or relative path to directory of ADR>
```

## Setting up a Kroki Service

Create docker-compose file for and start Kroki.

```bash
sudo mkdir /opt/kroki
cat <<EOF | sudo tee /opt/kroki/docker-compose.yaml
version: "3.8"
services:
  kroki:
    image: yuzutech/kroki:latest
    depends_on:
      - blockdiag
      - mermaid
      - bpmn
      - excalidraw
    environment:
      KROKI_BLOCKDIAG_HOST: blockdiag
      KROKI_MERMAID_HOST: mermaid
      KROKI_BPMN_HOST: bpmn
      KROKI_EXCALIDRAW_HOST: excalidraw
      KROKI_WIREVIZ_HOST: wireviz
    ports:
      - "8000:8000"
  blockdiag:
    image: yuzutech/kroki-blockdiag
    expose:
      - "8001"
  mermaid:
    image: yuzutech/kroki-mermaid
    expose:
      - "8002"
  bpmn:
    image: yuzutech/kroki-bpmn
    expose:
      - "8003"
  excalidraw:
    image: yuzutech/kroki-excalidraw
    expose:
      - "8004"
  wireviz:
    image: yuzutech/kroki-wireviz
    ports:
      - "8006"
EOF
(cd /opt/kroki && docker-compose up --detach)
```

Connect to the Kroki service using [http://localhost:8000](http://localhost:8000).

## Setting up Kroki CLI

Download and install Kroki CLI.

```bash
wget --continue https://github.com/yuzutech/kroki-cli/releases/download/v0.5.0/kroki-cli_0.5.0_linux_amd64.tar.gz
sudo tar -xzf kroki-cli_0.5.0_linux_amd64.tar.gz -C /usr/local/bin
```

Create Kroki CLI configuration file.

```bash
cat <<EOF | sudo tee /etc/kroki.yaml
endpoint: 'http://localhost:8000'
timeout: '30s'
EOF
```

Create Kroki CLI bash completion file.

```bash
kroki completion bash | sudo tee /etc/bash_completion.d/kroki
source /etc/bash_completion
```

Test Kroki CLI.

```bash
kroki --help
echo 'digraph G {Hello->World}' | kroki convert - -t graphviz -o -
```

You should see the following standard output.

```xml
<?xml version="1.0" encoding="UTF-8" standalone="no"?>
<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN"
 "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd">
<!-- Generated by graphviz version 9.0.0 (20230911.1827)
 -->
<!-- Title: G Pages: 1 -->
<svg width="89pt" height="116pt"
 viewBox="0.00 0.00 89.37 116.00" xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink">
<g id="graph0" class="graph" transform="scale(1 1) rotate(0) translate(4 112)">
<title>G</title>
<polygon fill="white" stroke="none" points="-4,4 -4,-112 85.37,-112 85.37,4 -4,4"/>
<!-- Hello -->
<g id="node1" class="node">
<title>Hello</title>
<ellipse fill="none" stroke="black" cx="40.69" cy="-90" rx="37.53" ry="18"/>
<text text-anchor="middle" x="40.69" y="-85.33" font-family="Times,serif" font-size="14.00">Hello</text>
</g>
<!-- World -->
<g id="node2" class="node">
<title>World</title>
<ellipse fill="none" stroke="black" cx="40.69" cy="-18" rx="40.69" ry="18"/>
<text text-anchor="middle" x="40.69" y="-13.32" font-family="Times,serif" font-size="14.00">World</text>
</g>
<!-- Hello&#45;&gt;World -->
<g id="edge1" class="edge">
<title>Hello&#45;&gt;World</title>
<path fill="none" stroke="black" d="M40.69,-71.7C40.69,-64.41 40.69,-55.73 40.69,-47.54"/>
<polygon fill="black" stroke="black" points="44.19,-47.62 40.69,-37.62 37.19,-47.62 44.19,-47.62"/>
</g>
</g>
</svg>
```

You can always replace stdin and stdout `-` with a file name. For example, to convert a Structurizr workspace.dsl file to SVG.

```bash
kroki convert workspace.dsl -t structurizr -o workspace.svg
```

This will just convert the first view in the workspace.dsl file. To convert a specific view, you can use the view key width curl. Unfortunately, diagram options are not supported by the Kroki CLI yet, but you can use the Kroki CLI to encode the diagram and then use curl to get the diagram view.

```bash
curl http://localhost:8000/structurizr/svg/$(kroki encode workspace.dsl)?view-key=architecturePublisherProject --output architecturePublisherProject.svg
```

## Setting up a Niolesk Kroki Interface Service

Create docker-compose file for and start Niolesk.

```bash
sudo mkdir /opt/niolesk
cat <<EOF | sudo tee /opt/niolesk/docker-compose.yaml
version: "3.8"
services:
  niolesk:
    image: "ghcr.io/webgiss/niolesk"
    ports:
      - "8017:80"
    hostname: "niolesk"
    restart: "always"
    environment:
      NIOLESK_KROKI_ENGINE: http://localhost:8000/
EOF
(cd /opt/niolesk && docker-compose up --detach)
```

Connect to the Niolesk service using [http://localhost:8017](http://localhost:8017).

## Setting up Structurizr Site Generator

Download and install Structurizr Site Generator.

```bash
docker pull ghcr.io/avisi-cloud/structurizr-site-generatr
docker run -it --rm ghcr.io/avisi-cloud/structurizr-site-generatr --help
docker run -it --rm -v $(pwd)/doc/design:/var/model ghcr.io/avisi-cloud/structurizr-site-generatr generate-site -w workspace.dsl
docker run -it --rm -v $(pwd)/doc/design:/var/model -p 8080:8080 ghcr.io/avisi-cloud/structurizr-site-generatr serve -w workspace.dsl

```

Create configuration files for Structurizr.

````bash
sudo mkdir /opt/structurizr-site-generatr

Create docker-compose file for and start structurizr-site-generatr.

```bash
cat <<EOF | sudo tee /opt/structurizr-site-generatr/docker-compose.yaml
version: "3.8"
services:
  structurizr-site-generatr:
    image: ghcr.io/avisi-cloud/structurizr-site-generatr:latest
    container_name: structurizr-site-generatr
    restart: unless-stopped
    ports:
      - 8081:8080/tcp
    volumes:
      - type: bind
        source: /opt/structurizr/structurizr.properties
        target: /usr/local/structurizr/structurizr.properties
        read_only: true
EOF
(cd /opt/structurizr-site-generatr && docker-compose up --detach)
````

# Arquitetura — Push-to-Talk em tempo real

> Documento de referência arquitetural para o MVP PTT. Este arquivo é também contexto permanente para desenvolvedores e LLMs que venham a contribuir com o projeto.
>
> **Status:** proposta inicial / decisões do MVP  
> **Escopo:** terminal PTT em Go, servidor PTT em Go, dashboard administrativo em TanStack Start  
> **Princípio central:** implementar primeiro um caminho de áudio funcional, mensurável e testável; manter os detalhes de infraestrutura substituíveis por meio de portas e adaptadores.

---

## 1. Visão do produto

O projeto implementa comunicação de voz half-duplex no estilo rádio comunicador: um terminal solicita o direito de falar, recebe autorização do servidor, captura o áudio enquanto o botão PTT estiver pressionado e transmite pacotes Opus para os demais terminais autorizados na sala.

O sistema será composto por três aplicações independentes dentro de um único monorepo:

1. **PTT Terminal (`Go`)** — aplicação de linha de comando que captura áudio do microfone, codifica PCM em Opus, transmite os pacotes por WebSocket e reproduz os pacotes recebidos. A arquitetura deve permitir substituir teclado e dispositivo de áudio por GPIO, botões físicos, placas de áudio e outros periféricos, visando computadores e Raspberry Pi.
2. **PTT Server (`Go`)** — serviço responsável por autenticação, conexões persistentes, salas, autorização exclusiva de fala (*floor control*), encaminhamento dos pacotes Opus e exposição de uma API administrativa.
3. **Dashboard (`TanStack Start`)** — aplicação web para visualizar o estado do servidor, conexões, terminais, salas, transmissões e métricas operacionais. Não participa do caminho de mídia do MVP.

### 1.1 Objetivos

- Transmitir áudio em tempo real usando **Opus** como codec e **WebSocket com mensagens binárias** como transporte inicial.
- Implementar comunicação half-duplex com controle de quem pode falar em cada sala.
- Manter terminal e servidor em Go, favorecendo concorrência, implantação simples e futura execução em hardware embarcado.
- Construir o dashboard com TanStack Start, React e TypeScript.
- Aplicar SOLID de forma pragmática, usando separação de responsabilidades, interfaces pequenas e inversão de dependência.
- Permitir testes unitários sem microfone, alto-falante, rede ou servidor reais.
- Permitir trocar implementações de áudio, codec, transporte, autenticação, armazenamento e distribuição sem reescrever as regras de negócio.
- Medir latência, conexões, filas, perdas internas e consumo de recursos desde o início.

### 1.2 Fora do escopo do primeiro MVP

- Vídeo, compartilhamento de tela ou chamadas full-duplex.
- Gravação, armazenamento ou transcrição de áudio.
- Criptografia ponta a ponta de mídia. O MVP deve usar WSS/TLS e controle de acesso no servidor, mas isso não equivale a E2EE.
- Cluster distribuído, balanceamento de salas entre múltiplos servidores ou coordenação distribuída de floor control.
- Persistência completa de usuários, dispositivos, salas e auditoria. O primeiro corte pode usar configuração e estado em memória.
- Aplicativo mobile ou cliente PTT executado diretamente no navegador.
- Transcodificação de áudio no servidor.

Esses itens podem entrar em versões futuras, mas não devem antecipar complexidade no núcleo do MVP.

---

## 2. Decisões arquiteturais

| Área | Decisão inicial | Motivo / observação |
|---|---|---|
| Backend de mídia | Go | Concorrência por goroutines, bom suporte a rede e binários simples de implantar. |
| Terminal | Go | Compartilha linguagem e contratos com o servidor; mantém caminho para PC e Raspberry Pi. |
| Dashboard | TanStack Start + React + TypeScript | Aplicação administrativa separada do serviço de mídia. |
| Transporte de mídia | WebSocket sobre TLS (`WSS`) | Atende ao requisito do MVP e simplifica conexão através de redes e proxies HTTP. |
| Formato de mídia | Pacote Opus em mensagem WebSocket binária | Evita JSON/Base64 e não exige decodificação no servidor. |
| Codec inicial | libopus por adaptador Go | Implementação madura e apropriada para voz; dependência nativa deve ficar isolada. |
| Captura/reprodução inicial | `malgo` (bindings Go para miniaudio) | Abstrai APIs de áudio de diferentes sistemas operacionais. |
| WebSocket Go | `github.com/coder/websocket` | API idiomática, integração com `context.Context` e suporte a cancelamento. |
| Estado do MVP | Em memória | Reduz dependências até validar o fluxo de voz e o modelo de concorrência. |
| Contratos | JSON para controle; binário versionado para áudio | Separa mensagens administrativas/de controle do fluxo contínuo de áudio. |
| Observabilidade | Logs estruturados + métricas Prometheus | Permite avaliar capacidade e latência antes de escalar horizontalmente. |

### 2.1 Opus e parâmetros de áudio

Configuração inicial recomendada para experimentação:

- Amostragem interna: **48 kHz**.
- Canais: **mono**.
- PCM interno: **signed 16-bit little-endian** (S16LE), quando suportado/configurado pelo dispositivo.
- Duração inicial por frame Opus: **20 ms**.
- Amostras por frame mono: `48.000 × 0,020 = 960` amostras.
- Aplicação do encoder: modo otimizado para voz/VoIP.
- Bitrate inicial de avaliação: **24 kbit/s**, ajustável por configuração e testes de inteligibilidade.

Opus admite frames de 2,5, 5, 10, 20, 40 ou 60 ms e pacotes com até 120 ms de áudio. Vinte milissegundos são um ponto inicial razoável para equilibrar latência e eficiência, mas o valor final deve ser medido em redes e equipamentos reais. A referência normativa é a [RFC 6716](https://www.rfc-editor.org/rfc/rfc6716.html).

**Importante:** o servidor não codifica nem decodifica Opus no fluxo normal. O terminal codifica antes do envio e decodifica depois do recebimento. O servidor valida envelope, autorização e limites e encaminha os bytes do payload.

### 2.2 Dependências nativas e Raspberry Pi

A biblioteca `hraban/opus` utiliza CGO e depende de libopus instalada no sistema de build/execução. `malgo` também usa CGO e fornece bindings para miniaudio. Isso é aceitável para o primeiro MVP, mas deve ser documentado no processo de build.

Para o primeiro teste em Raspberry Pi, preferir compilação nativa no próprio dispositivo ou uma toolchain ARM64/ARM apropriada. Não prometer cross-compilation simples enquanto os alvos e as bibliotecas nativas não forem validados.

A interface de codec deve permitir avaliar outro encoder no futuro. Uma implementação Opus em Go puro encontrada durante a pesquisa possui decoder completo, mas seu encoder é CELT-only; por isso, não é a escolha inicial para voz em baixa taxa de bits sem testes comparativos.

---

## 3. Princípios de arquitetura e SOLID

O projeto usa arquitetura hexagonal (*Ports and Adapters*) com casos de uso explícitos. SOLID orienta a organização; não é motivo para criar interfaces para cada struct nem camadas sem comportamento.

### 3.1 Single Responsibility Principle (SRP)

Cada componente deve ter uma razão principal para mudar:

- Captura de áudio não conhece WebSocket.
- Codec não conhece teclado, salas ou autenticação.
- Cliente WebSocket não decide quem tem o direito de falar.
- Servidor WebSocket não contém as regras de negócio de floor control.
- Dashboard não implementa regras de encaminhamento de áudio.

### 3.2 Open/Closed Principle (OCP)

O comportamento central deve ser extensível por implementação de interfaces, sem modificar as regras de negócio já testadas.

Exemplos:

- `AudioInput`: implementação `MalgoAudioInput` agora; implementação ALSA direta ou outra placa no futuro.
- `PTTInput`: teclado agora; GPIO ou botão físico no Raspberry Pi depois.
- `AudioCodec`: adaptador libopus agora; outro binding compatível no futuro.
- `RealtimeTransport`: WebSocket agora; WebRTC/UDP experimental posteriormente.
- `FloorCoordinator`: em memória agora; coordenação compartilhada quando houver necessidade real de múltiplas instâncias.

### 3.3 Liskov Substitution Principle (LSP)

Qualquer implementação de uma porta deve respeitar o contrato semântico da interface. Por exemplo, toda implementação de `AudioInput` deve entregar blocos PCM com o formato contratado, respeitar cancelamento e encerrar seus recursos de forma previsível.

### 3.4 Interface Segregation Principle (ISP)

Preferir interfaces pequenas e orientadas ao consumidor. Evitar uma interface única `Device` com métodos de captura, reprodução, configuração de rede e controle PTT.

### 3.5 Dependency Inversion Principle (DIP)

Casos de uso dependem de abstrações próprias do projeto. Bibliotecas externas (`malgo`, libopus, `coder/websocket`, sistema operacional) ficam nos adaptadores e não devem vazar para o domínio.

### 3.6 Regra prática

- Não criar uma interface sem pelo menos uma necessidade concreta de substituição, isolamento em teste ou limite arquitetural.
- Não criar um framework genérico de plugins no MVP.
- Construir dependências explicitamente nos pontos de composição (`main`/`bootstrap`).
- Manter os construtores pequenos e verificáveis.
- Não permitir que pacotes de domínio importem pacotes de infraestrutura.

---

## 4. Visão de componentes

```mermaid
flowchart TB
    subgraph Terminal[PTT Terminal — Go]
      PTTButton[PTT Input]
      Capture[Audio Input]
      Encode[Opus Encoder]
      Client[WebSocket Client]
      Decode[Opus Decoder]
      Playback[Audio Output]
      TerminalCore[PTT Application / Domain]
      PTTButton --> TerminalCore
      Capture --> Encode --> Client
      Client --> Decode --> Playback
      TerminalCore --> Capture
      TerminalCore --> Client
    end

    subgraph Server[PTT Server — Go]
      WS[WebSocket Handler]
      Auth[Authentication]
      App[Application Use Cases]
      Floor[Room / Floor Control]
      Router[Audio Router / Fan-out]
      Admin[Admin HTTP API]
      Metrics[Metrics / Logs]
      WS --> Auth --> App
      App --> Floor
      App --> Router
      Admin --> App
      App --> Metrics
    end

    subgraph Dashboard[Dashboard — TanStack Start]
      UI[Admin UI]
      API[Typed Admin API Client]
      UI --> API
    end

    Client <-->|WSS: control + Opus binary| WS
    API <-->|HTTPS: REST| Admin
```

### 4.1 Plano de controle e plano de mídia

O protocolo deve distinguir dois tipos de mensagem:

- **Plano de controle:** mensagens JSON para autenticação lógica, conexão, entrada em sala, solicitação/liberação de fala, concessão/negação do floor e eventos de presença.
- **Plano de mídia:** mensagens WebSocket binárias contendo um envelope pequeno e um pacote Opus.

Não transmitir áudio como JSON, Base64 ou strings. Não aplicar `permessage-deflate` ao payload Opus: o codec já comprime o áudio e a compressão adicional normalmente adiciona custo sem benefício significativo.

O dashboard usa a API HTTP administrativa. Ele não deve se conectar ao endpoint WebSocket de mídia.

---

## 5. Fluxo PTT ponta a ponta

### 5.1 Inicialização do terminal

1. Ler configuração (URL do servidor, token, sala padrão, dispositivo e parâmetros de áudio).
2. Inicializar adaptador de entrada PTT (teclado no primeiro MVP).
3. Inicializar dispositivo de captura e reprodução.
4. Inicializar encoder/decoder Opus com parâmetros compatíveis.
5. Abrir conexão WSS e autenticar.
6. Entrar na sala autorizada.
7. Iniciar loops de leitura, escrita e processamento de áudio com cancelamento via `context.Context`.

### 5.2 Transmitir áudio

1. Usuário pressiona o controle PTT.
2. Terminal envia `floor.request`.
3. Servidor verifica identidade, participação na sala e disponibilidade do floor.
4. Se disponível, servidor cria uma concessão de fala (*floor lease*) e envia `floor.granted`.
5. Terminal começa a capturar PCM, agrupar blocos de 20 ms e codificá-los em pacotes Opus.
6. Cada pacote é enviado como uma mensagem WebSocket binária.
7. Servidor valida remetente, sala, lease, envelope e limites; então encaminha o pacote para os demais participantes da sala.
8. Destinatários recebem os pacotes, fazem decodificação Opus e enviam PCM para o dispositivo de saída.
9. Usuário solta o controle; terminal envia `floor.release`.
10. Servidor libera o floor e notifica os participantes com `talk.stop`/`floor.released`.

### 5.3 Regras fundamentais do floor control

- Uma sala possui no máximo um transmissor ativo no MVP.
- O servidor é a autoridade final sobre quem pode transmitir. Nunca confiar em um campo `speakerId` declarado pelo cliente.
- Uma solicitação simultânea deve ser resolvida de forma atômica.
- Um cliente só envia mídia se possuir um floor lease ativo e válido.
- O floor deve ser liberado em `floor.release`, desconexão, timeout ou revogação administrativa.
- O servidor deve rejeitar áudio de cliente que não possua o floor.
- O terminal não deve retomar automaticamente uma transmissão após reconexão; deve autenticar e solicitar o floor novamente.
- A política de fila de solicitações deve ser definida e testada. Para o primeiro corte, usar concessão imediata ao primeiro pedido aceito e negar pedidos concorrentes com estado explícito (`busy`). Uma fila justa pode ser adicionada depois.

---

## 6. Protocolo WebSocket

### 6.1 Endpoint e versão

Endpoint proposto:

```text
wss://<host>/ws/v1/ptt
```

Subprotocol sugerido:

```text
ptt.v1
```

A versão faz parte do contrato. Alterações incompatíveis devem criar uma nova versão, em vez de modificar silenciosamente o formato usado por terminais já implantados.

### 6.2 Mensagens de controle

Mensagens de controle são frames WebSocket de texto, codificados em JSON UTF-8. Envelope inicial:

```json
{
  "version": 1,
  "type": "floor.request",
  "requestId": "req-unique-id",
  "payload": {
    "roomId": "room-01"
  }
}
```

Eventos mínimos previstos:

| Evento | Direção | Finalidade |
|---|---|---|
| `session.authenticate` | Terminal → Servidor | Autenticar a conexão, caso a autenticação não seja feita no handshake. |
| `session.ready` | Servidor → Terminal | Confirmar identidade e capacidades de protocolo. |
| `room.join` | Terminal → Servidor | Solicitar entrada em uma sala. |
| `room.joined` | Servidor → Terminal | Confirmar entrada e fornecer estado inicial. |
| `room.left` | Servidor → Terminal | Confirmar saída da sala. |
| `floor.request` | Terminal → Servidor | Solicitar direito de fala. |
| `floor.granted` | Servidor → Terminal | Conceder direito de fala e identificar o stream. |
| `floor.denied` | Servidor → Terminal | Negar solicitação (`busy`, `forbidden`, `invalid_state`, etc.). |
| `floor.release` | Terminal → Servidor | Liberar o direito de fala. |
| `floor.released` | Servidor → Participantes | Informar liberação do floor. |
| `floor.revoked` | Servidor → Terminal/Participantes | Revogação pelo servidor. |
| `talk.start` | Servidor → Participantes | Informar início da transmissão e speaker autorizado. |
| `talk.stop` | Servidor → Participantes | Informar fim da transmissão. |
| `error` | Servidor → Terminal | Informar erro com código estável e mensagem segura. |
| `ping` / `pong` | Bidirecional | Saúde da conexão e detecção de clientes inativos. |

Os nomes e payloads são contratos, não nomes de funções internas. A implementação deve centralizar seus tipos e validações em um único pacote de protocolo.

### 6.3 Mensagem binária de áudio

Cada mensagem WebSocket binária contém um cabeçalho fixo seguido de um pacote Opus:

| Offset | Tamanho | Campo | Descrição |
|---:|---:|---|---|
| 0 | 1 byte | `version` | Versão do envelope binário; inicialmente `1`. |
| 1 | 1 byte | `flags` | Reservado para flags versionadas; iniciar em zero. |
| 2 | 2 bytes | `reserved` | Reservado; enviar zero e rejeitar valores não suportados. |
| 4 | 4 bytes | `sequence` | Contador crescente por stream, em big-endian. |
| 8 | 4 bytes | `timestamp` | Posição temporal em amostras na escala de 48 kHz, em big-endian. |
| 12 | variável | `opusPayload` | Bytes do pacote Opus, sem Base64 e sem JSON. |

Para frames de 20 ms em clock de 48 kHz, o timestamp avança 960 unidades por frame. A sequência avança uma unidade por mensagem de áudio. O timestamp é útil para medir e reconstruir cadência; não é horário de parede.

O `streamId`, `speakerId` e `roomId` são associados pelo servidor ao contexto de uma concessão de floor ativa e comunicados em eventos de controle. Não aceitar que o cliente escolha livremente o speaker de uma mensagem de mídia.

### 6.4 Validação do protocolo

- Validar tipo de mensagem (controle ou binária) antes de processar.
- Validar versão, tamanho mínimo do cabeçalho, flags reservadas e tamanho máximo.
- Validar que o remetente pertence à sala e possui floor lease ativo.
- Validar limites de taxa e tamanho por conexão.
- Rejeitar formatos ou versões não suportados com erro controlado e fechamento apropriado.
- Proteger parsing contra payloads truncados, excessivos e malformados.
- Manter fixtures binárias (*golden files*) para verificar compatibilidade entre versões Go e TypeScript, quando aplicável.

### 6.5 Limite importante do WebSocket/TCP

WebSocket normalmente opera sobre TCP. Isso oferece entrega ordenada e retransmissão, mas uma perda de pacote TCP pode atrasar dados posteriores (*head-of-line blocking*). Não é correto tratar WebSocket como UDP nem supor que pacotes atrasados simplesmente desaparecem.

Mitigações para o MVP:

- Frames curtos de áudio (iniciar com 20 ms).
- Filas de saída limitadas por cliente.
- Descartar mídia ainda não enviada quando ela já estiver obsoleta, em vez de acumular latência indefinidamente.
- Priorizar mensagens de controle sobre mídia pendente.
- Medir tempo em fila e atraso de ponta a ponta.
- Desconectar clientes persistentemente lentos, quando necessário.

Se os testes demonstrarem que o transporte TCP não atende à latência desejada em redes reais, implementar uma nova porta de transporte e avaliar WebRTC/UDP. Não tentar converter o WebSocket em um protocolo UDP improvisado.

---

## 7. Organização do monorepo

### 7.1 Estratégia

Usar um único monorepo com:

- Um módulo Go na raiz para compartilhar contratos Go e simplificar testes integrados entre server e terminal.
- `pnpm-workspace.yaml` para o dashboard e futuros pacotes TypeScript.
- `Makefile` para comandos comuns de desenvolvimento e CI.
- Contratos versionados em diretório próprio.

Essa estratégia evita introduzir vários módulos Go antes de existir uma necessidade real de publicação independente. Os executáveis continuam separados e podem ser compilados/implantados individualmente.

### 7.2 Estrutura proposta

```text
ptt/
├── apps/
│   └── dashboard/                 # TanStack Start + React + TypeScript
│       ├── src/
│       │   ├── routes/            # Rotas file-based
│       │   ├── features/          # Conexões, salas, terminais, métricas
│       │   ├── components/        # Componentes compartilhados de UI
│       │   └── lib/               # API client, config, helpers
│       ├── package.json
│       └── tsconfig.json
│
├── cmd/
│   ├── ptt-server/
│   │   └── main.go                # Composition root do servidor
│   └── ptt-terminal/
│       └── main.go                # Composition root do terminal
│
├── internal/
│   ├── server/
│   │   ├── domain/                # Room, Participant, FloorLease e regras
│   │   ├── application/           # Use cases e orquestração
│   │   ├── ports/                 # Interfaces requeridas pelos use cases
│   │   ├── adapters/
│   │   │   ├── websocket/         # Handler e sessão WebSocket
│   │   │   ├── httpadmin/         # REST API administrativa
│   │   │   ├── auth/              # Token verifier
│   │   │   ├── memory/            # Estado em memória do MVP
│   │   │   └── telemetry/         # Métricas e logs
│   │   └── bootstrap/             # Construção das dependências
│   │
│   └── terminal/
│       ├── domain/                # Estado PTT e regras locais
│       ├── application/           # Iniciar/parar transmissão, receber áudio
│       ├── ports/                 # AudioInput, AudioOutput, Codec, Transport...
│       ├── adapters/
│       │   ├── audio/malgo/       # Captura e reprodução via miniaudio
│       │   ├── codec/opus/        # Adaptador da libopus
│       │   ├── transport/websocket/ # Cliente WebSocket
│       │   ├── input/keyboard/    # Tecla PTT do MVP
│       │   └── config/            # Configuração do terminal
│       └── bootstrap/
│
├── pkg/
│   └── protocol/                  # Tipos, codecs e validação do protocolo Go
│
├── contracts/
│   ├── websocket/                 # JSON Schema das mensagens de controle
│   ├── binary/                    # Especificação do envelope de áudio
│   └── openapi.yaml               # Contrato HTTP administrativo
│
├── docs/
│   ├── architecture/              # ADRs e diagramas adicionais
│   └── operations/                # Build, deploy e troubleshooting
│
├── go.mod
├── go.sum
├── package.json
├── pnpm-workspace.yaml
├── Makefile
├── .env.example
└── ARCHITECTURE.md
```

### 7.3 Regras de dependência

- `domain` não importa `application`, `adapters`, `malgo`, libopus ou WebSocket.
- `application` pode importar `domain` e `ports`, nunca implementações concretas.
- `ports` contém interfaces pertencentes ao consumidor da dependência.
- `adapters` implementa portas e pode importar bibliotecas externas.
- `bootstrap` e `cmd/*/main.go` são os únicos lugares autorizados a conhecer implementações concretas de várias camadas para montar o grafo de dependências.
- `pkg/protocol` contém contrato compartilhado, sem regra de negócio de servidor ou terminal.
- O dashboard consome contratos HTTP e não importa ou replica a implementação interna do servidor.

---

## 8. Limites dos módulos e interfaces principais

Os nomes abaixo são contratos conceituais. A assinatura exata deve ser ajustada durante a implementação, mantendo interfaces pequenas.

### 8.1 Terminal — portas

```go
// AudioInput entrega blocos PCM no formato acordado.
type AudioInput interface {
    Start(ctx context.Context) error
    Read(ctx context.Context) (PCMFrame, error)
    Close() error
}

type AudioOutput interface {
    Start(ctx context.Context) error
    Write(ctx context.Context, frame PCMFrame) error
    Close() error
}

type AudioCodec interface {
    Encode(frame PCMFrame) (OpusPacket, error)
    Decode(packet OpusPacket) (PCMFrame, error)
    Close() error
}

type RealtimeTransport interface {
    Connect(ctx context.Context, credentials Credentials) error
    SendControl(ctx context.Context, message ControlMessage) error
    SendAudio(ctx context.Context, packet AudioPacket) error
    Receive(ctx context.Context) (ServerMessage, error)
    Close() error
}

type PTTInput interface {
    Events(ctx context.Context) (<-chan PTTEvent, error)
}
```

Observações:

- `PCMFrame` deve carregar ou estar associado a sample rate, canais e formato. Não deixar o formato implícito entre adaptadores.
- `AudioCodec` deve ser criado por stream/sessão, evitando compartilhar estado mutável de encoder/decoder entre goroutines ou streams.
- O callback do dispositivo de áudio não deve fazer I/O de rede nem bloquear esperando o servidor. Deve alimentar uma fila limitada e pré-alocada/processada por outra goroutine.
- Captura e reprodução são portas separadas para permitir dispositivos diferentes ou loopback em testes.

### 8.2 Servidor — portas

Conjunto inicial sugerido:

- `TokenVerifier`: valida credenciais e produz uma identidade autenticada.
- `RoomRepository` ou `RoomRegistry`: consulta e mantém o estado de salas/participantes.
- `FloorCoordinator`: concede, consulta e libera o direito de fala de uma sala.
- `AudioFanout`: encaminha pacote de áudio aos destinatários de uma sala, exceto o remetente.
- `ConnectionRegistry`: registra e remove conexões ativas.
- `MetricsRecorder`: registra eventos e medidas relevantes.
- `Clock`: permite testar timeouts e expiração de floor sem depender de relógio real.

No MVP, implementar essas portas com estado em memória. Não adicionar Redis, NATS ou banco de dados até que um requisito mensurável exija persistência ou múltiplas instâncias.

### 8.3 Casos de uso do servidor

- `AuthenticateConnection`
- `JoinRoom`
- `LeaveRoom`
- `RequestFloor`
- `ReleaseFloor`
- `PublishAudioPacket`
- `DisconnectParticipant`
- `GetServerOverview`
- `ListActiveConnections`
- `ListRooms`

Cada caso de uso deve validar as regras de domínio e delegar I/O para portas. O handler WebSocket converte frames em comandos e converte resultados em mensagens de protocolo; ele não deve conter política de floor control.

---

## 9. Concorrência e backpressure no servidor

### 9.1 Modelo de conexão

Para cada conexão WebSocket, iniciar pelo menos:

- Um loop de leitura, responsável por receber mensagens e validar o envelope.
- Um loop de escrita, responsável por serializar/envia mensagens ao socket.
- Uma fila de saída limitada, usada pelo roteador para entregar mensagens à conexão.

Mesmo que a biblioteca WebSocket permita escritas concorrentes, manter um único writer por conexão simplifica ordenação, prioridade de mensagens e controle de backpressure.

### 9.2 Fan-out

Ao receber um pacote de áudio autorizado:

1. Identificar sala e conjunto de participantes conectados.
2. Excluir o próprio remetente.
3. Enfileirar o mesmo payload para cada destinatário.
4. Não esperar que todos os destinatários escrevam antes de continuar.
5. Isolar falha ou lentidão de um destinatário dos demais.

O servidor não deve realizar uma escrita de rede sequencial dentro do loop que recebe áudio.

### 9.3 Filas e clientes lentos

- Todas as filas de áudio devem ter limite explícito.
- Não permitir crescimento ilimitado de memória.
- Mensagens de controle (`floor.revoked`, `talk.stop`, `error`, etc.) têm prioridade sobre mídia ainda não enviada.
- Quando a fila de áudio estiver cheia, descartar pacotes ainda pendentes que já estejam atrasados, registrar o descarte e manter a fila próxima do tempo real.
- Se a conexão permanecer congestionada, encerrá-la de forma controlada.
- Expor métricas de fila, descarte e atraso.

O tamanho inicial da fila deve ser configurável e validado em testes. Como ponto de partida, testar uma fila de 5 a 8 frames de 20 ms, em vez de buffers de vários segundos.

### 9.4 Estado compartilhado

A implementação em memória é válida apenas para uma instância do servidor. Se houver múltiplas instâncias, conexões da mesma sala podem cair em processos diferentes e o estado de floor/participantes deixa de ser global.

Antes de escalar horizontalmente, introduzir implementações compartilhadas das portas `FloorCoordinator`, `RoomRegistry` e `AudioFanout`. A escolha entre Redis, NATS ou outra tecnologia deve ser feita com base em testes e requisitos; não é uma dependência obrigatória do MVP.

---

## 10. API administrativa e dashboard

O dashboard é um plano de gerenciamento, não um cliente de mídia.

### 10.1 API REST inicial

Prefixo proposto: `/api/v1/admin`.

Endpoints possíveis para o primeiro MVP:

| Método | Endpoint | Finalidade |
|---|---|---|
| `GET` | `/health/live` | Processo está vivo. |
| `GET` | `/health/ready` | Serviço está pronto para aceitar conexões. |
| `GET` | `/api/v1/admin/overview` | Resumo de conexões, salas e transmissões. |
| `GET` | `/api/v1/admin/connections` | Lista de conexões ativas. |
| `GET` | `/api/v1/admin/rooms` | Lista de salas e estado atual. |
| `GET` | `/api/v1/admin/metrics` | Métricas administrativas resumidas, se necessário. |

A API de métricas Prometheus pode usar endpoint separado, protegido de acordo com o ambiente. O dashboard não deve consumir diretamente métricas internas sem contrato estável.

### 10.2 Dashboard

Estrutura de features sugerida:

- `overview`: estado geral do servidor.
- `connections`: terminais conectados, estado, versão e última atividade.
- `rooms`: salas, participantes e transmissor atual.
- `transmissions`: eventos recentes de início/fim de fala, sem persistir áudio.
- `settings`: configurações administrativas quando existirem.

Para o MVP, polling HTTP periódico é suficiente. Adicionar SSE ou um canal de eventos administrativo somente se a atualização por polling não atender ao uso real.

O TanStack Start oferece rotas baseadas em arquivos e rotas de servidor, mas o serviço Go continua sendo o proprietário da API administrativa e do endpoint WebSocket de mídia. O dashboard deve chamar a API Go por um cliente HTTP tipado.

---

## 11. Segurança

Mesmo em um MVP, aplicar os seguintes controles desde o início:

- Usar `WSS`/TLS fora de ambiente local controlado.
- Autenticar antes de permitir entrada em sala ou envio de áudio.
- Autorizar explicitamente a participação do terminal na sala.
- Validar o floor lease no servidor para cada pacote de áudio.
- Limitar tamanho de mensagens, taxa de eventos de controle e taxa de mídia.
- Configurar timeout de leitura, escrita e heartbeat.
- Validar `Origin` quando aplicável; não usar `Origin` como substituto de autenticação para clientes Go.
- Não registrar tokens, segredos ou payloads de áudio nos logs.
- Não aceitar `roomId`, `speakerId` ou permissões enviados pelo terminal como prova de autorização.
- Proteger endpoints administrativos com autenticação/autorização próprias.
- Restringir endpoints de profiling e métricas ao ambiente operacional confiável.
- Fechar conexões e liberar floor ao detectar sessão inválida, timeout ou encerramento.

Para o primeiro teste local, pode existir um token de desenvolvimento configurado por variável de ambiente. Não reutilizar essa estratégia como sistema final de identidade de dispositivos.

---

## 12. Observabilidade e métricas

A aplicação deve ser diagnosticável sem capturar ou armazenar áudio.

### 12.1 Logs estruturados

Registrar eventos como:

- conexão aceita/recusada;
- autenticação bem-sucedida/falha;
- entrada/saída de sala;
- concessão/liberação/revogação de floor;
- desconexão e motivo;
- fila de áudio saturada;
- protocolo inválido;
- erro de dispositivo/codec.

Incluir IDs de conexão, dispositivo, usuário, sala e stream quando disponíveis. Nunca incluir tokens ou bytes de áudio.

### 12.2 Métricas mínimas

- `ptt_websocket_connections_active`
- `ptt_websocket_connections_total`
- `ptt_audio_packets_received_total`
- `ptt_audio_packets_forwarded_total`
- `ptt_audio_packets_dropped_total`
- `ptt_audio_queue_depth`
- `ptt_audio_queue_delay_seconds`
- `ptt_floor_requests_total`
- `ptt_floor_grants_total`
- `ptt_floor_denials_total`
- `ptt_floor_lease_duration_seconds`
- `ptt_room_participants`
- `ptt_audio_processing_duration_seconds`

Medir também a latência percebida em testes de ponta a ponta, desde a captura até a reprodução. Não confundir duração de processamento do servidor com latência total da rede.

### 12.3 Metas de desempenho

Não definir capacidade máxima de conexões com base apenas em estimativas. Criar benchmarks e testes de carga, variando:

- quantidade de conexões simultâneas;
- quantidade de salas;
- quantidade de ouvintes por sala;
- taxa de mensagens por segundo;
- quantidade de transmissores ativos (um por sala no MVP);
- latência, jitter e perda/congestionamento simulados;
- consumo de CPU e memória.

Como hipótese inicial de avaliação em LAN, pode-se adotar latência ponta a ponta p95 inferior a 250 ms como objetivo experimental, e depois ajustar com medições em PC, rede real e Raspberry Pi. Isso não é uma garantia nem um SLO validado.

---

## 13. Estratégia de testes

A arquitetura deve permitir testar comportamento sem depender de microfone, alto-falante ou rede real.

### 13.1 Testes unitários — domínio

Servidor:

- Uma sala não concede dois floors simultâneos.
- Usuário fora da sala não consegue solicitar floor.
- Usuário sem floor não publica áudio.
- `floor.release` libera o transmissor correto.
- Desconexão libera o floor.
- Lease expirado não autoriza novas mensagens.
- Solicitações concorrentes produzem um único vencedor.

Terminal:

- Máquina de estados PTT (`idle`, `requesting`, `transmitting`, `receiving`, `reconnecting` conforme necessidade).
- Pressionar PTT solicita o floor uma única vez.
- Iniciar captura somente após concessão.
- Soltar PTT interrompe captura/envio e libera floor.
- Reconexão não retoma transmissão sem nova autorização.

### 13.2 Testes de aplicação com fakes

Criar implementações falsas de:

- `AudioInput` e `AudioOutput`;
- `AudioCodec`;
- `RealtimeTransport`;
- `FloorCoordinator`;
- `TokenVerifier`;
- `Clock`.

Isso permite testar a orquestração e os fluxos sem hardware ou bibliotecas nativas.

### 13.3 Testes de protocolo

- Serialização/desserialização JSON.
- Cabeçalho binário com valores conhecidos (*golden tests*).
- Mensagens truncadas e payloads acima do limite.
- Versão desconhecida e flags reservadas.
- Sequência e timestamp.
- Compatibilidade entre implementação Go e contratos TypeScript.
- Fuzz testing dos parsers binários e JSON.

### 13.4 Testes do codec

- Encode/decode de frames de 20 ms.
- Validação de quantidade de amostras e canais.
- Testes com silêncio, voz sintética e arquivos de referência licenciados adequadamente.
- Verificação de clipping, underrun e overrun.
- Medição de tempo de encode/decode por frame.

Testes de codec devem usar a implementação real em um conjunto de integração, mas os testes de domínio não devem depender dela.

### 13.5 Testes de integração WebSocket

- Conexão e autenticação.
- Entrada e saída de sala.
- Solicitação, concessão, negação e liberação de floor.
- Encaminhamento de pacote binário a todos os ouvintes elegíveis.
- Não encaminhar áudio ao remetente.
- Rejeitar mídia sem floor.
- Desconexão inesperada.
- Cliente lento e fila saturada.
- Cancelamento de contexto e encerramento limpo.

### 13.6 Testes ponta a ponta

Cenário mínimo:

1. Iniciar um servidor.
2. Iniciar dois terminais conectados à mesma sala.
3. Terminal A solicita o floor e transmite áudio.
4. Terminal B recebe e reproduz o áudio.
5. Terminal B tenta falar ao mesmo tempo e recebe `busy`.
6. Terminal A libera o floor.
7. Terminal B solicita o floor e passa a transmitir.

Depois repetir com dispositivos virtuais/loopback e hardware real.

### 13.7 Qualidade no CI

Comandos esperados, adaptados aos scripts reais do repositório:

```bash
go test ./...
go test -race ./...
go vet ./...

pnpm --dir apps/dashboard lint
pnpm --dir apps/dashboard typecheck
pnpm --dir apps/dashboard test
pnpm --dir apps/dashboard build
```

A pipeline deve incluir análise estática e testes de protocolo. Testes que exigem dispositivo físico podem ficar em uma etapa de hardware/integration separada.

---

## 14. Plano de implementação do MVP

Implementar em fatias verticais, garantindo que cada etapa termine com algo executável e testável.

### Fase 1 — Fundação do monorepo

- Criar estrutura de diretórios, `go.mod`, workspace pnpm, Makefile e configuração de lint.
- Definir convenção de configuração por ambiente.
- Criar `pkg/protocol` e schemas em `contracts`.
- Criar comandos vazios `ptt-server` e `ptt-terminal`.
- Configurar testes e CI inicial.

**Critério de saída:** server e terminal compilam; dashboard inicia; pipeline executa testes.

### Fase 2 — Domínio e floor control

- Implementar entidades/regras de sala, participante e concessão de floor.
- Implementar casos de uso sem WebSocket.
- Criar testes unitários de concorrência e liberação por desconexão/timeout.
- Usar relógio e armazenamento em memória substituíveis.

**Critério de saída:** regras de quem pode falar estão cobertas por testes e não conhecem transporte.

### Fase 3 — Protocolo e servidor WebSocket

- Implementar envelope de controle JSON.
- Implementar parsing do frame binário de áudio.
- Implementar autenticação inicial de desenvolvimento.
- Implementar conexão, join room e floor control via WebSocket.
- Implementar fila limitada por conexão e writer dedicado.
- Implementar roteamento de payload Opus sem decodificar.

**Critério de saída:** dois clientes de teste trocam mensagens e o servidor encaminha payload binário somente quando o emissor tem floor.

### Fase 4 — Codec e áudio no terminal

- Implementar portas de captura, reprodução e codec.
- Adicionar adaptador `malgo`.
- Adicionar adaptador libopus.
- Implementar pipeline PCM → Opus → WebSocket e WebSocket → Opus → PCM.
- Implementar entrada PTT por teclado.
- Isolar callback de áudio das operações de rede usando filas limitadas.

**Critério de saída:** dois terminais físicos ou um terminal e um cliente de teste conseguem conversar com áudio real.

### Fase 5 — API administrativa e dashboard

- Expor health checks e endpoints administrativos.
- Implementar visão geral, lista de conexões e salas.
- Adicionar atualização periódica por polling.
- Proteger endpoints com autenticação administrativa.

**Critério de saída:** dashboard reflete o estado real do servidor sem acessar o plano de mídia.

### Fase 6 — Medição e endurecimento

- Adicionar métricas Prometheus e logs estruturados.
- Testar clientes lentos, filas, desconexões e concorrência.
- Medir latência ponta a ponta e consumo de recursos.
- Documentar build Linux/Windows/macOS conforme os alvos efetivamente testados.
- Fazer primeiro teste em Raspberry Pi e registrar limitações de CGO, arquitetura e dispositivo de áudio.

**Critério de saída:** MVP reproduzível, com limites conhecidos e relatório de desempenho medido.

---

## 15. Regras para futuras contribuições e LLMs

Esta seção deve ser lida antes de implementar novas funcionalidades ou alterar arquitetura.

### 15.1 Regras obrigatórias

1. **Preservar os limites de dependência.** Domínio não importa bibliotecas de infraestrutura.
2. **Não colocar lógica de negócio em handlers.** Handlers adaptam protocolos para casos de uso.
3. **Não transmitir PCM pela rede.** O plano de mídia transporta pacotes Opus, salvo decisão arquitetural formal.
4. **Não usar JSON/Base64 para áudio.** Áudio é mensagem WebSocket binária.
5. **Não decodificar/transcodificar no servidor no fluxo normal.** O servidor encaminha bytes Opus.
6. **Não confiar no cliente para decidir quem fala.** O servidor controla floor e valida cada pacote.
7. **Não compartilhar instâncias mutáveis de encoder/decoder entre streams ou goroutines.**
8. **Não fazer I/O de rede no callback do dispositivo de áudio.** Usar fila limitada e processamento assíncrono.
9. **Não criar filas ilimitadas.** Toda fila de áudio deve ter capacidade e política de saturação definidas.
10. **Não introduzir Redis, NATS, banco de dados ou cluster sem requisito comprovado.** Primeiro validar o MVP de instância única.
11. **Não acoplar o dashboard ao WebSocket de áudio.** Dashboard usa API administrativa.
12. **Não adicionar interfaces genéricas sem motivo concreto.** As portas devem refletir necessidades reais do consumidor.
13. **Manter contratos versionados.** Alterações incompatíveis exigem versão nova ou migração explícita.
14. **Adicionar testes ao alterar regras de domínio, protocolo ou concorrência.**
15. **Medir antes de otimizar ou afirmar capacidade de conexões.**

### 15.2 Como adicionar um novo dispositivo de áudio

1. Implementar a porta `AudioInput` e/ou `AudioOutput` no pacote de adaptadores.
2. Garantir o mesmo contrato PCM (sample rate, canais, formato e duração de frame).
3. Tratar start, cancelamento, erro e close corretamente.
4. Criar testes do adaptador e testar no dispositivo físico.
5. Registrar o adaptador no `bootstrap` por configuração.
6. Não modificar os casos de uso PTT se o contrato da porta continuar válido.

Exemplo futuro: implementar `GPIOPTTInput` para botão físico no Raspberry Pi e registrá-lo como outra implementação de `PTTInput`.

### 15.3 Como substituir o transporte

1. Definir o requisito medido que o WebSocket não atende.
2. Implementar novo adaptador da porta de transporte, sem alterar casos de uso.
3. Preservar semântica de autenticação, sala, floor, stream, sequência e encerramento.
4. Criar testes de contrato equivalentes para ambos os transportes.
5. Só então comparar latência, CPU, memória e complexidade operacional.

### 15.4 Como habilitar múltiplas instâncias do servidor

1. Confirmar a necessidade por teste de carga ou disponibilidade.
2. Definir consistência e atomicidade necessárias para floor control.
3. Implementar coordenação compartilhada e roteamento entre instâncias atrás das portas existentes.
4. Definir afinidade de conexão ou roteamento de mídia entre nós.
5. Testar expiração de lease, falha de nó, reconexão e duplicidade de eventos.
6. Documentar a garantia de consistência e os modos de falha.

### 15.5 Formato de uma decisão arquitetural

Decisões que alterem protocolos, limites de módulos, persistência, segurança ou topologia devem ser registradas em `docs/architecture/ADR-NNN-titulo.md`, contendo:

- Contexto e problema.
- Requisitos e restrições.
- Opções consideradas.
- Decisão escolhida.
- Consequências positivas e negativas.
- Plano de migração, quando houver.

Não reescrever este documento para esconder decisões antigas: registrar a mudança e atualizar o status das decisões afetadas.

---

## 16. Referências técnicas

- [RFC 6716 — Definition of the Opus Audio Codec](https://www.rfc-editor.org/rfc/rfc6716.html)
- [RFC 7587 — RTP Payload Format for the Opus Speech and Audio Codec](https://www.rfc-editor.org/rfc/rfc7587.html)
- [coder/websocket — Go WebSocket library](https://github.com/coder/websocket)
- [hraban/opus — Go wrapper for libopus](https://github.com/hraban/opus)
- [gen2brain/malgo — Go bindings for miniaudio](https://github.com/gen2brain/malgo)
- [TanStack Start — Routing](https://tanstack.com/start/latest/docs/framework/react/guide/routing)
- [TanStack Start — Server Routes](https://tanstack.com/start/latest/docs/framework/react/guide/server-routes)

---

## 17. Resumo executivo

O MVP deve provar primeiro o seguinte caminho:

```text
Botão PTT
   ↓
Solicitação de floor
   ↓
Servidor autoriza um único transmissor
   ↓
Captura PCM (20 ms)
   ↓
Encoder Opus
   ↓
WebSocket binário
   ↓
Servidor valida e encaminha o pacote
   ↓
WebSocket binário no destinatário
   ↓
Decoder Opus
   ↓
Reprodução de áudio
```

A regra mais importante para preservar a arquitetura é: **o domínio conhece intenções e regras PTT; os adaptadores conhecem hardware, codec, rede e frameworks**. O servidor controla autorização e roteamento; o terminal controla captura, codificação, decodificação e reprodução; o dashboard controla apenas a visualização e administração.

Essa separação torna o MVP pequeno o suficiente para validar rapidamente e mantém pontos de extensão claros para Raspberry Pi, novos dispositivos, transporte alternativo, persistência e escala horizontal.

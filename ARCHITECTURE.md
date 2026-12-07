# Arquitetura — LinkPTT

> Documento de referência arquitetural do LinkPTT. Deve ser lido antes de implementar novas funcionalidades ou alterar limites entre módulos. Também serve como contexto para desenvolvedores e ferramentas de IA que contribuam com o projeto.
>
> **Status:** MVP funcional em desenvolvimento. O caminho de áudio terminal-servidor e a operação multi-room estão implementados; a API de salas está disponível. Dashboard, autenticação completa, observabilidade operacional e escala horizontal permanecem como evolução planejada.
>
> **Última revisão:** 2026-12-07.
>
> **Escopo atual:** servidor PTT em Go, terminal PTT em Go, protocolo de controle JSON, protocolo binário de áudio Opus V1/V2, persistência PostgreSQL dos identificadores de salas e API HTTP para gerenciamento de salas.
>
> **Princípio central:** manter as regras de domínio independentes de rede, hardware e persistência; validar o comportamento com testes automatizados e experimentos reais; não declarar como implementada uma capacidade que ainda seja apenas uma decisão ou objetivo futuro.

---

## 1. Visão do produto

O LinkPTT implementa comunicação de voz half-duplex no estilo rádio comunicador. Um terminal entra em uma ou mais salas, solicita o direito de falar em uma sala selecionada, recebe uma concessão temporária (*floor lease*), captura áudio enquanto transmite e envia pacotes Opus ao servidor. O servidor valida a participação e a concessão antes de encaminhar o pacote aos demais participantes da mesma sala.

### 1.1 Aplicações e responsabilidades

O monorepo contém três áreas de produto, com níveis diferentes de maturidade:

1. **PTT Server (`Go`) — implementado.** Mantém conexões WebSocket, sessões e participantes por sala, coordena o direito de fala, valida pacotes de áudio, encaminha mídia, persiste identificadores de salas no PostgreSQL e expõe endpoints HTTP para salas e health check.
2. **PTT Terminal (`Go`) — implementado.** Aplicação de linha de comando que conecta ao servidor, participa de várias salas pela mesma conexão WebSocket, permite selecionar a sala de transmissão, captura PCM, codifica Opus, transmite áudio e reproduz os fluxos recebidos.
3. **Dashboard (`TanStack Start`, React e TypeScript) — planejado / scaffold inicial.** O diretório `apps/dashboard` existe, mas ainda não representa um dashboard administrativo funcional. A aplicação futura deverá consumir a API HTTP Go e não participar do caminho de mídia.

### 1.2 Capacidades implementadas

- Comunicação de voz half-duplex usando Opus e mensagens binárias WebSocket.
- Controle de fala por sala, com no máximo um transmissor ativo em cada sala.
- Uma conexão terminal pode participar de múltiplas salas simultaneamente.
- Uma conexão terminal pode transmitir em somente uma sala por vez.
- O áudio recebido é separado por sala, submetido a buffers de jitter e decodificado com estado independente por sala.
- Os frames disponíveis de diferentes salas são combinados em uma única saída de áudio do terminal.
- O servidor identifica o destino do áudio V2 pelo `RoomID` do envelope e valida a sala e o lease antes do fan-out.
- O lease de fala tem duração limitada e é renovado automaticamente pelo terminal enquanto a transmissão permanece ativa.
- O identificador da sala é persistido em PostgreSQL; participantes e leases permanecem em memória.
- API HTTP para criar, listar, consultar e encerrar salas.
- Testes unitários, testes de integração de adaptadores e verificações com detector de condições de corrida.

### 1.3 Fora do escopo atual

- Vídeo, compartilhamento de tela e chamadas full-duplex.
- Gravação, armazenamento ou transcrição de áudio.
- Criptografia ponta a ponta (E2EE).
- Autenticação completa de usuários/dispositivos e autorização administrativa baseada em identidade persistente.
- Persistência de participantes, conexões, leases, histórico e auditoria.
- Cluster distribuído, balanceamento de salas entre processos e coordenação distribuída de floor control.
- Aplicativo mobile ou cliente PTT executado diretamente no navegador.
- Transcodificação ou decodificação de Opus no caminho normal do servidor.
- Métricas Prometheus e dashboard operacional completo.

Esses itens podem ser adicionados quando houver requisitos concretos, sem antecipar complexidade no domínio atual.

---

## 2. Decisões arquiteturais atuais

A tabela distingue o comportamento presente do objetivo ou da limitação conhecida.

| Área | Decisão / estado atual | Observação |
|---|---|---|
| Backend | Go | Um módulo Go na raiz do monorepo. |
| Terminal | Go | Executável separado em `cmd/terminal`. |
| Dashboard | TanStack Start + React + TypeScript | Scaffold inicial; integração administrativa ainda pendente. |
| Transporte em tempo real | WebSocket | Endpoint atual: `ws://<host>:<port>/ws`. WSS/TLS é requisito para implantação fora de ambiente local confiável, mas não deve ser presumido como configurado pelo servidor atual. |
| Controle WebSocket | JSON UTF-8 em mensagens de texto | Envelope versionado, atualmente com versão de controle 1. |
| Mídia WebSocket | Mensagens binárias com pacotes Opus | Envelope binário V1 e V2; V2 inclui `RoomID`. |
| Codec | `github.com/thesyncim/gopus` | Adaptador em `internal/terminal/adapters/audio/opus`. |
| Captura de áudio | `github.com/gen2brain/malgo` | Adaptador baseado em miniaudio. |
| Reprodução de áudio | `github.com/ebitengine/oto/v3` | Saída PCM no terminal. |
| WebSocket Go | `github.com/coder/websocket` | Utilizado no gateway do servidor e no cliente terminal. |
| Persistência | PostgreSQL via `pgx/v5` | Persiste os IDs das salas. Participantes e floor leases são estado em memória. |
| Repositório em memória | Implementação de teste / alternativa | Mantido para testes e isolamento dos casos de uso. O servidor atual compõe o repositório PostgreSQL. |
| Duração padrão do floor lease | 30 segundos | Configurada em `cmd/server/dependencies.go`; o terminal renova automaticamente a concessão. |
| Distribuição de mídia | Fan-out em memória, por sala | Adequado a uma única instância do servidor. |
| JavaScript package manager | Bun | O projeto mantém `bun.lock`; não documentar pnpm como ferramenta atual. |
| Versão Go do módulo | Go 1.27.4 | Conforme `go.mod` atual. |

### 2.1 Parâmetros de áudio

Parâmetros usados pela implementação atual:

- Sample rate: **48 kHz**.
- Canais: **mono**.
- PCM: **signed 16-bit little-endian (S16LE)**.
- Frame de áudio: **20 ms**.
- Amostras por frame mono: `48.000 × 0,020 = 960`.
- Bitrate padrão do encoder: **32 kbit/s**.
- Encoder de voz: configuração Opus para voz/VoIP com DTX habilitado pelo construtor `NewVoiceEncoder`.

Esses parâmetros são defaults da implementação, não uma promessa de qualidade ou latência em toda rede e dispositivo. Alterações devem ser acompanhadas de testes de codec e validação ponta a ponta.

O servidor não codifica nem decodifica Opus no fluxo normal. O terminal codifica antes do envio e decodifica após o recebimento. O servidor valida o envelope, a sala, a participação, a concessão de fala e os limites da mensagem; depois encaminha os bytes binários aos destinatários da sala.

### 2.2 Persistência e ciclo de vida do estado

O PostgreSQL atualmente persiste os identificadores das salas. A migração está em `migrations/server/000001_create_rooms.up.sql` e sua reversão em `000001_create_rooms.down.sql`.

O agregado `domain.Room` contém em memória:

- participantes atualmente conectados;
- floor lease atualmente ativo, quando existe;
- estado de fechamento do agregado.

O repositório PostgreSQL mantém um cache de agregados `Room` no processo para que consultas repetidas reutilizem a mesma instância e preservem o estado volátil enquanto o processo estiver ativo.

**Consequência importante:** após reiniciar o servidor, os IDs das salas continuam no banco, mas os agregados são reconstruídos sem participantes e sem floor lease. Participantes, conexões, leases, assinaturas de eventos e roteamento de áudio não são restaurados do PostgreSQL.

A persistência atual, portanto, não deve ser descrita como persistência completa de sessões ou do estado de comunicação.

### 2.3 Dependências nativas e hardware

Os adaptadores de áudio isolam as bibliotecas externas das regras de aplicação. `malgo` utiliza miniaudio para captura; `oto` fornece a saída de áudio; `gopus` realiza codificação e decodificação Opus.

A compatibilidade de build e execução depende do sistema operacional, arquitetura e bibliotecas exigidas pelas dependências escolhidas. Raspberry Pi e outros alvos ARM devem ser validados com compilação e teste no hardware ou em uma toolchain compatível. Não presumir cross-compilation funcional sem essa validação.

---

## 3. Princípios de arquitetura e SOLID

O projeto utiliza arquitetura hexagonal (*Ports and Adapters*) e casos de uso explícitos. SOLID orienta a organização; não justifica criar interfaces para cada struct nem camadas sem responsabilidade própria.

### 3.1 Single Responsibility Principle (SRP)

Cada componente deve ter uma razão principal para mudar:

- Captura de áudio não conhece WebSocket.
- Codec não conhece teclado, salas ou autenticação.
- Cliente WebSocket transporta mensagens; não decide quem tem direito de falar.
- Handler WebSocket traduz mensagens e orquestra casos de uso; não deve duplicar regras de domínio de floor control.
- Repositório persiste ou recupera dados; não decide política de transmissão.
- Dashboard, quando implementado, consome API e não implementa o roteamento de áudio.

### 3.2 Open/Closed Principle (OCP)

O comportamento central deve ser extensível por implementações de portas sem modificar regras de negócio já testadas.

Exemplos atuais e extensões possíveis:

- `AudioInput`: adaptador `malgo` atual; outro dispositivo ou GPIO pode ser adicionado por outro adaptador.
- `AudioOutput`: adaptador `oto` atual; outra saída pode implementar a mesma porta.
- `AudioEncoder` / `AudioDecoder`: adaptador Opus atual; outra implementação compatível pode ser avaliada.
- `Transport`: WebSocket atual; outro transporte exigiria implementação e testes de contrato equivalentes.
- `RoomReader` / `RoomCreator` / `RoomDeleter`: repositórios PostgreSQL e memória implementam os contratos exigidos pelos casos de uso.
- Distribuição de áudio: o fan-out atual é local ao processo; uma solução entre instâncias deverá ser introduzida atrás de uma abstração apropriada quando necessária.

### 3.3 Liskov Substitution Principle (LSP)

Qualquer implementação de uma porta deve respeitar o contrato semântico da interface. Por exemplo, todo `AudioInput` deve entregar frames PCM no formato e cadência contratados, permitir encerramento previsível e não transferir para o consumidor a responsabilidade por recursos internos do dispositivo.

### 3.4 Interface Segregation Principle (ISP)

Preferir interfaces pequenas e orientadas ao consumidor. Evitar uma interface única `Device` que reúna captura, reprodução, configuração de rede e controle PTT.

### 3.5 Dependency Inversion Principle (DIP)

Casos de uso dependem de abstrações definidas pelo projeto. Bibliotecas externas (`malgo`, `oto`, `gopus`, `coder/websocket`, `pgx` e o sistema operacional) ficam nos adaptadores ou na infraestrutura e não devem vazar para o domínio.

### 3.6 Regras práticas

- Não criar uma interface sem necessidade concreta de substituição, isolamento em teste ou limite arquitetural.
- Não criar um framework genérico de plugins no MVP.
- Construir dependências explicitamente nos pontos de composição (`cmd/server` e `cmd/terminal`).
- Manter construtores pequenos e verificáveis.
- Não permitir que pacotes de domínio importem pacotes de infraestrutura.
- Não chamar uma capacidade de “implementada” quando ainda estiver somente planejada ou representada por scaffold.

---

## 4. Visão de componentes

### 4.1 Visão geral

```mermaid
flowchart TB
    subgraph Terminal[PTT Terminal — Go]
        CLI[CLI / Room Registry]
        Session[Session / WebSocket Client]
        Capture[malgo Audio Input]
        Encoder[Opus Encoder]
        Buffers[Jitter Buffers por Sala]
        Decoders[Decoders Opus por Sala]
        Mixer[Mixagem PCM]
        Output[oto Audio Output]
        CLI --> Session
        CLI --> Capture
        Capture --> Encoder --> Session
        Session --> Buffers --> Decoders --> Mixer --> Output
    end

    subgraph Server[PTT Server — Go]
        Gateway[WebSocket Gateway]
        Control[Control Handler / Session State]
        Audio[Audio Handler]
        Hub[AudioHub por Sala]
        UseCases[Application Use Cases]
        Domain[Room / Participant / FloorLease]
        EventBus[Event Bus por Sala]
        HTTP[HTTP Room Handler]
        Repository[PostgreSQL Room Repository]
        DB[(PostgreSQL)]
        Gateway --> Control
        Gateway --> Audio
        Control --> UseCases --> Domain
        Control --> EventBus
        Audio --> UseCases
        Audio --> Hub
        HTTP --> UseCases
        UseCases --> Repository --> DB
    end

    Session <-->|WebSocket: controle JSON + áudio binário| Gateway
    Dashboard[Dashboard futuro — TanStack Start] -->|HTTP JSON| HTTP
```

O diagrama representa os limites conceituais. O grafo de dependências é montado em `cmd/server/dependencies.go` e `cmd/server/main.go`; o terminal realiza sua composição em `cmd/terminal/main.go`.

### 4.2 Plano de controle e plano de mídia

O protocolo distingue dois tipos de mensagem:

- **Plano de controle:** mensagens WebSocket de texto em JSON para entrada e saída de sala, solicitação, renovação e liberação de PTT e eventos de participantes e concessão.
- **Plano de mídia:** mensagens WebSocket binárias contendo envelope versionado e pacote Opus.

Não transmitir áudio como JSON, Base64 ou strings. Não aplicar `permessage-deflate` ao payload Opus sem evidência de benefício; o codec já comprime o áudio e compressão adicional pode adicionar custo.

O dashboard usa a API HTTP administrativa. Não deve conectar ao endpoint WebSocket de mídia.

### 4.3 Isolamento por sala

O isolamento multi-room é uma propriedade central do sistema:

- No servidor, cada conexão mantém um mapa de `roomID` para estado de participação (`roomSessionState`).
- Cada estado de sala possui seu `participantID`, lease, assinatura de eventos e rotina de encaminhamento de eventos.
- O `AudioHub` mantém participantes e conexões agrupados por `roomID`.
- No terminal, `terminalRoomRegistry` mantém as salas ingressadas e a seleção ativa.
- O terminal mantém jitter buffer e decoder independentes para cada sala.

Nenhum buffer, decoder, assinatura de eventos ou registro de participantes de uma sala deve ser reutilizado implicitamente por outra.

---

## 5. Fluxos PTT e regras de negócio

### 5.1 Inicialização do servidor

1. Ler `LINKPTT_DATABASE_URL` do ambiente.
2. Abrir o pool PostgreSQL e validar a conexão.
3. Construir o repositório PostgreSQL e as dependências de aplicação.
4. Construir o event bus, o `AudioHub`, os handlers HTTP/WebSocket e o gateway.
5. Escutar no endereço definido por `LINKPTT_SERVER_ADDR`; o default atual é `127.0.0.1:8080`.
6. Encerrar o servidor de forma controlada quando receber sinal de interrupção ou término.

O processo não carrega automaticamente um arquivo `.env`. As variáveis devem ser fornecidas pelo ambiente, Compose, gerenciador de processos ou carregadas explicitamente no shell durante desenvolvimento.

### 5.2 Inicialização do terminal

1. Ler o endpoint WebSocket (default atual: `ws://127.0.0.1:8080/ws`; pode ser substituído pela flag `-server`).
2. Abrir o transporte WebSocket e criar a sessão terminal.
3. Inicializar a saída de áudio.
4. Criar fábrica de decoders Opus e os buffers de jitter por sala.
5. Iniciar observação da sessão e loop de reprodução.
6. Aceitar comandos da CLI para entrar em salas, selecionar uma sala e solicitar o PTT.

### 5.3 Entrada em múltiplas salas

1. O terminal envia `room.join` com o `room_id` desejado.
2. O servidor verifica o estado da sala e executa o caso de uso `JoinRoom`.
3. O servidor gera um `participant_id` para aquela participação, registra a conexão no `AudioHub` da sala e assina os eventos da sala.
4. O servidor responde `room.joined` com `room_id` e `participant_id`.
5. O terminal registra a participação no seu `terminalRoomRegistry`.
6. O mesmo fluxo pode ser repetido para outras salas sem abrir outra conexão WebSocket.

O `participant_id` é associado à participação daquela conexão em uma sala; não deve ser tratado como uma identidade de usuário ou dispositivo autenticado.

### 5.4 Transmitir áudio em uma sala

1. O operador seleciona a sala com `use <room-id>`.
2. O terminal envia `ptt.request` para a sala selecionada.
3. O servidor verifica se o participante pertence à sala e se o floor está disponível.
4. Se disponível, o servidor cria uma concessão com duração limitada e envia `ptt.granted`; caso contrário, envia uma negação explícita, como `busy`.
5. O terminal inicia a renovação automática do lease por meio de `FloorLeaseKeeper`.
6. O terminal inicia captura PCM e codifica frames de 20 ms em Opus.
7. O terminal envia cada pacote em mensagem WebSocket binária V2, incluindo o `RoomID`.
8. O servidor decodifica o envelope, confirma a sala transmissora da sessão, verifica participação e lease e encaminha o pacote aos demais participantes daquela sala.
9. O terminal interrompe a captura ao executar `mic-stop` ou `send-mic` terminar; o pacote final pode marcar `TalkspurtEnd`.
10. O terminal solicita `ptt.release`; o servidor libera o floor e publica o evento correspondente.

### 5.5 Recepção simultânea de várias salas

1. A sessão terminal recebe frames binários da conexão WebSocket.
2. O decoder de protocolo identifica o `RoomID` de cada frame V2.
3. `RoomAudioJitterBuffers` encaminha o frame ao buffer da sala correspondente.
4. A cada tick de reprodução, o terminal retira os frames disponíveis dos buffers.
5. `RoomAudioPlayback` usa um decoder Opus específico por sala.
6. Os samples PCM das salas disponíveis são somados e limitados ao intervalo `int16` para evitar overflow (*clipping*).
7. O PCM resultante é enviado uma vez à saída de áudio do terminal.

Se não houver frame disponível de uma sala em um tick, ela não contribui áudio naquele tick. A estratégia de jitter e mixagem deve continuar testável independentemente do dispositivo físico.

### 5.6 Regras fundamentais do floor control

- Cada sala possui no máximo um transmissor ativo por vez.
- Salas diferentes podem ter transmissores diferentes simultaneamente.
- Uma conexão terminal pode participar de várias salas, mas pode transmitir em somente uma sala por vez.
- A autoridade sobre o floor é do servidor; o terminal não pode declarar a si próprio transmissor.
- Toda solicitação deve validar a participação do terminal na sala.
- Todo pacote de áudio recebido deve ser validado contra a sala e o lease ativo do participante.
- A renovação automática deve parar quando o lease for liberado, expirar ou apresentar erro.
- O floor deve ser liberado em `ptt.release`, saída da sala, desconexão ou expiração do lease.
- Um terminal não deve retomar transmissão automaticamente após reconexão; deve entrar na sala e solicitar o floor novamente.
- A política atual é concessão imediata ao primeiro pedido aceito e negação de solicitações concorrentes com floor ocupado. Não há fila de espera implementada.

---

## 6. Protocolos WebSocket

### 6.1 Endpoint atual

O endpoint WebSocket atual é:

```text
ws://<host>:<port>/ws
```

No desenvolvimento local, o terminal usa por padrão:

```text
ws://127.0.0.1:8080/ws
```

O endpoint pode ser alterado com a flag `-server` do terminal. WSS/TLS deve ser habilitado na implantação por terminação TLS adequada; não presumir que o servidor atual configura TLS internamente.

### 6.2 Mensagens de controle

Mensagens de controle são frames WebSocket de texto codificados em JSON UTF-8.

Envelope atual:

```json
{
  "version": 1,
  "type": "ptt.request",
  "request_id": "request-unique-id",
  "payload": {
    "room_id": "room-01"
  }
}
```

`request_id` é opcional no envelope. `payload` contém os campos específicos da mensagem. O tamanho máximo definido para mensagem de controle é 64 KiB. A versão de controle atual é `1`.

Tipos de controle implementados no pacote `pkg/protocol`:

| Tipo | Direção / finalidade |
|---|---|
| `room.join` | Terminal solicita entrada em uma sala. |
| `room.joined` | Servidor confirma entrada e informa `participant_id`. |
| `room.leave` | Terminal solicita saída de uma sala. |
| `room.left` | Servidor confirma a saída. |
| `room.participant_joined` | Evento de entrada de outro participante. |
| `room.participant_left` | Evento de saída de outro participante. |
| `ptt.request` | Terminal solicita o floor para uma sala. |
| `ptt.granted` | Servidor concede o floor e informa o lease. |
| `ptt.denied` | Servidor nega o pedido, por exemplo porque a sala está ocupada. |
| `ptt.renew` | Terminal solicita renovação do lease. |
| `ptt.renewed` | Servidor confirma a renovação. |
| `ptt.release` | Terminal solicita liberação do lease. |
| `ptt.released` | Servidor confirma que o floor foi liberado. |
| `ptt.expired` | Informa que o lease expirou. |
| `error` | Informa erro de protocolo ou operação. |

Os nomes e payloads são contratos públicos entre terminal e servidor. Alterações devem ser feitas em `pkg/protocol` e cobertas por testes de serialização e integração.

### 6.3 Envelope binário de áudio V1

A V1 usa cabeçalho fixo de 18 bytes, seguido pelo payload Opus:

| Offset | Tamanho | Campo | Descrição |
|---:|---:|---|---|
| 0 | 4 bytes | `magic` | Bytes ASCII `LPTT`. |
| 4 | 1 byte | `version` | Versão do envelope: `1`. |
| 5 | 1 byte | `packet_type` | Tipo de pacote; atualmente Opus (`1`). |
| 6 | 2 bytes | `flags` | Flags em big-endian. |
| 8 | 4 bytes | `sequence` | Sequência em big-endian. |
| 12 | 4 bytes | `timestamp` | Timestamp em big-endian, em unidades de amostra na escala de 48 kHz. |
| 16 | 2 bytes | `payload_length` | Comprimento do payload Opus em big-endian. |
| 18 | variável | `opus_payload` | Bytes do pacote Opus. |

Na V1, `RoomID` não está no frame binário. Ela permanece suportada para compatibilidade com clientes de sala única; no handler, o servidor associa esse frame ao contexto de transmissão ativo da sessão.

### 6.4 Envelope binário de áudio V2

A V2 mantém os primeiros 18 bytes da V1 e adiciona o comprimento e o identificador da sala:

| Offset | Tamanho | Campo | Descrição |
|---:|---:|---|---|
| 0–17 | 18 bytes | Cabeçalho comum | Mesmo layout da V1, com `version = 2`. |
| 18 | 1 byte | `room_id_length` | Quantidade de bytes UTF-8 do identificador da sala. |
| 19 | variável | `room_id` | Identificador da sala; máximo de 128 bytes. |
| após `room_id` | variável | `opus_payload` | Payload Opus, cujo tamanho é informado em `payload_length`. |

O cabeçalho fixo da V2 tem 19 bytes, antes do `RoomID` e do payload. A mensagem máxima é limitada por `AudioV2HeaderSize + MaxAudioRoomIDLength + MaxAudioPayloadSize`.

Comportamento do encoder/decoder atual:

- O encoder gera V1 quando `AudioFrame.RoomID` está vazio.
- O encoder gera V2 quando `AudioFrame.RoomID` está preenchido.
- O decoder aceita V1 e V2.
- A V2 valida que o `RoomID` não está vazio, não possui espaços externos, tem UTF-8 válido e não ultrapassa 128 bytes.
- O payload deve ter tamanho válido e corresponder exatamente ao tamanho total do frame.
- Flags desconhecidas, versão não suportada, tipo de pacote inválido e envelopes truncados são rejeitados.

Flags de áudio atualmente definidas:

- `AudioFlagTalkspurtStart`: início de um segmento de fala.
- `AudioFlagTalkspurtEnd`: encerramento de um segmento de fala.

O campo `sequence` avança por pacote transmitido. O `timestamp` representa a posição na linha do tempo de amostras e avança conforme o frame PCM, inclusive quando DTX suprime um pacote. Para frames de 20 ms em 48 kHz, o avanço nominal é 960 amostras.

### 6.5 Roteamento e validação de áudio

Para frames V2:

1. Decodificar `RoomID` do envelope.
2. Confirmar que corresponde à sala na qual a sessão está autorizada a transmitir.
3. Localizar o estado da participação correspondente na sessão.
4. Confirmar lease válido por meio do caso de uso de autorização de áudio.
5. Encaminhar o pacote somente aos demais participantes registrados no `AudioHub` daquela sala.

O servidor não deve aceitar o `RoomID` de um frame como prova de autorização. Ele é um seletor de roteamento que precisa coincidir com o estado validado pelo servidor.

Para V1, que não carrega `RoomID`, o servidor usa a sala transmissora associada ao estado de controle da sessão. A V2 é o formato usado pelo terminal multi-room.

### 6.6 Validação geral do protocolo

- Validar o tipo de mensagem (texto ou binária) antes de processar.
- Validar versão, magic, tipo de pacote, flags, tamanhos e comprimento declarado.
- Validar o `RoomID` da V2.
- Validar participação e floor lease no servidor para cada pacote de áudio.
- Aplicar limite de tamanho de mensagem no WebSocket.
- Rejeitar formatos ou versões não suportados com erro controlado.
- Cobrir parsing de dados truncados, excessivos e malformados com testes.
- Preservar compatibilidade V1/V2 explicitamente; alterações incompatíveis devem criar versão nova ou migração deliberada.

### 6.7 Limite importante do WebSocket/TCP

WebSocket normalmente opera sobre TCP. Isso oferece entrega ordenada e retransmissão, mas uma perda de pacote TCP pode atrasar dados posteriores (*head-of-line blocking*). Não tratar WebSocket como UDP nem supor que pacotes atrasados simplesmente desaparecem.

Mitigações e responsabilidades do MVP:

- Frames curtos de áudio (20 ms).
- Filas de saída limitadas por conexão.
- Backpressure explícita e desconexão controlada de clientes persistentemente lentos.
- Buffers de jitter limitados no terminal.
- Medição futura do tempo em fila e atraso ponta a ponta.

Se testes em redes reais mostrarem que TCP não atende aos requisitos de latência, avaliar outro transporte atrás de uma porta; não improvisar um protocolo UDP dentro do WebSocket.

---

## 7. Organização do monorepo

### 7.1 Estratégia atual

- Um módulo Go na raiz para compartilhar contratos e simplificar testes entre servidor e terminal.
- Bun para instalar e gerenciar dependências JavaScript.
- `Makefile` para tarefas comuns de desenvolvimento e build.
- `pkg/protocol` para contratos Go compartilhados entre cliente e servidor.
- Migrações PostgreSQL em `migrations/server`.
- Executáveis separados, que podem ser compilados e implantados individualmente.

### 7.2 Estrutura atual relevante

```text
linkptt/
├── apps/
│   └── dashboard/                     # TanStack Start scaffold; ainda não funcional
├── cmd/
│   ├── server/
│   │   ├── dependencies.go            # Composition root / grafo de dependências
│   │   └── main.go                    # Inicialização HTTP e WebSocket
│   └── terminal/
│       ├── main.go                    # Composition root e CLI
│       ├── room_state.go              # Registro de salas locais e sala ativa
│       └── room_state_test.go
├── internal/
│   ├── server/
│   │   ├── domain/                    # Room, Participant, FloorLease e regras
│   │   ├── application/               # Casos de uso, eventos, portas e erros
│   │   ├── adapters/
│   │   │   └── websocket/             # Gateway, controle, áudio, conexão e AudioHub
│   │   ├── infrastructure/
│   │   │   ├── clock/                 # Relógio do sistema
│   │   │   ├── eventbus/              # Eventos e assinaturas por sala
│   │   │   ├── httpserver/            # Health check, API de salas e router
│   │   │   ├── identity/              # Geração de UUID
│   │   │   ├── memory/                # Repositório em memória
│   │   │   └── postgres/              # Pool e repositório PostgreSQL
│   │   └── ports/                     # Reservado; contratos atuais do servidor ficam em application
│   └── terminal/
│       ├── application/               # Session, PTT lease, transmissão e pipeline de áudio
│       ├── ports/                     # Portas de áudio, codec e transporte
│       └── adapters/
│           ├── audio/
│           │   ├── malgo/             # Captura PCM
│           │   ├── opus/              # Encoder/decoder Opus
│           │   └── oto/               # Saída PCM
│           └── transport/websocket/   # Cliente WebSocket
├── migrations/
│   └── server/                        # Migrações PostgreSQL
├── pkg/
│   └── protocol/                      # Controle JSON e envelope binário de áudio
├── contracts/                         # Reservado para schemas e contratos externos
├── docs/                              # Documentação e ADRs
├── .env.example
├── docker-compose.yml
├── go.mod
├── go.sum
├── bun.lock
├── package.json
├── Makefile
└── ARCHITECTURE.md
```

A árvore acima destaca os diretórios e arquivos relevantes para a arquitetura; testes e arquivos auxiliares foram omitidos para facilitar a leitura.

### 7.3 Regras de dependência

- `internal/server/domain` não importa `application`, `adapters`, bibliotecas de banco ou WebSocket.
- `internal/server/application` pode importar `domain`; contém casos de uso e as interfaces requeridas por eles, incluindo `RoomReader`, `RoomCreator`, `RoomDeleter`, `Clock`, `IDGenerator` e `EventPublisher`.
- `internal/server/adapters/websocket` adapta mensagens e conexões às operações de aplicação.
- `internal/server/infrastructure` implementa persistência, relógio, event bus e HTTP.
- `internal/terminal/application` coordena sessão, transmissão, leases, jitter e reprodução sem depender diretamente de dispositivos concretos.
- `internal/terminal/ports` contém abstrações para áudio, codec e transporte.
- `internal/terminal/adapters` implementa essas portas com bibliotecas externas.
- `cmd/server` e `cmd/terminal` são pontos de composição e podem conhecer implementações concretas.
- `pkg/protocol` compartilha contratos de controle e áudio sem incorporar regras de negócio do domínio.
- O dashboard consome contratos HTTP; não importa pacotes internos do servidor.

---

## 8. Limites dos módulos e interfaces principais

Os exemplos desta seção são contratos conceituais. A assinatura real deve ser consultada no código-fonte antes de alterar uma interface. Quando uma interface mudar, atualizar também todas as implementações de produção, fakes e mocks dos testes.

### 8.1 Servidor — domínio e aplicação

Entidades principais:

- `Room`: agregado que contém ID, participantes, floor lease e estado de fechamento; sincroniza seu estado interno.
- `Participant`: participação identificada dentro de uma sala.
- `FloorLease`: concessão temporária que associa lease, participante e expiração.

Casos de uso atuais:

- `CreateRoom`
- `CloseRoom`
- `JoinRoom`
- `LeaveRoom`
- `RequestFloor`
- `RenewFloor`
- `ReleaseFloor`
- `AuthorizeAudio`

A porta de leitura de sala inclui consulta individual e listagem (`FindByID` e `FindAll`). Os contratos de criação e exclusão são separados (`RoomCreator` e `RoomDeleter`).

### 8.2 Servidor — adaptadores e infraestrutura

- `Gateway`: aceita conexão WebSocket e aplica limites de mensagem.
- `ControlHandler`: processa controle da sessão; mantém participações múltiplas por conexão e uma única sala transmissora por vez.
- `AudioHandler`: valida autorização de áudio e encaminha pacotes.
- `AudioHub`: registra conexões por sala e encaminha aos participantes da mesma sala, exceto o remetente.
- `EventBus`: distribui eventos de domínio por sala para os assinantes daquela sala.
- `RoomHandler`: expõe endpoints HTTP de salas.
- `RoomRepository` PostgreSQL: persiste IDs e mantém cache dos agregados carregados.

### 8.3 Terminal — aplicação e portas

Responsabilidades atuais:

- `Session`: mantém a sessão de transporte e expõe controle e áudio recebidos.
- `FloorLeaseKeeper`: renova automaticamente uma concessão e interrompe a renovação durante a liberação.
- `MicrophoneTransmitter`: captura frames PCM, codifica Opus e envia frames identificados por sala.
- `RoomAudioJitterBuffers`: mantém buffer de jitter por `RoomID`.
- `RoomAudioPlayback`: mantém decoder por sala, combina samples disponíveis e envia PCM à saída.
- `terminalRoomRegistry`: mantém salas ingressadas, sala selecionada, lease e estado local de transmissão.

As portas de terminal incluem abstrações de entrada e saída de áudio, codec e transporte. Adaptadores concretos não devem ser instanciados dentro dos casos de uso.

---

## 9. Concorrência, isolamento e backpressure

### 9.1 Modelo de conexão no servidor

A conexão WebSocket possui um único estado de sessão, com mapa de salas participantes. Cada sala mantém seu próprio estado de participação, inscrição de eventos e lease. A conexão registra no máximo uma `transmittingRoomID` ativa por vez.

O servidor deve manter leitura e escrita da conexão sob regras explícitas de concorrência. A fila de saída da conexão é limitada; a escrita de rede não deve bloquear o domínio ou o loop de fan-out de forma indefinida.

### 9.2 Fan-out por sala

Ao receber pacote de áudio autorizado:

1. Determinar a sala validada do pacote.
2. Buscar participantes registrados naquela sala.
3. Excluir a conexão remetente.
4. Enfileirar o mesmo payload binário aos destinatários.
5. Isolar falha ou lentidão de um destinatário dos demais.

O `AudioHub` organiza os destinatários por `roomID`. Um participante de outra sala não deve receber o pacote.

### 9.3 Clientes lentos e filas

- Todas as filas de áudio devem ter capacidade limitada.
- Não permitir crescimento ilimitado de memória.
- Uma falha de entrega a um destinatário não deve impedir a entrega aos demais.
- Quando a fila de saída ficar saturada, aplicar a política de descarte/desconexão definida pelo adaptador, registrar o evento e evitar latência acumulada indefinidamente.
- Expor métricas de fila e descarte quando a camada de observabilidade for implementada.

Os limites atuais devem ser conferidos nos construtores e nas constantes dos adaptadores antes de alterar a configuração. Não documentar um limite diferente do valor definido no código.

### 9.4 Terminal: recursos por sala e transmissão exclusiva

- O registry terminal mantém uma entrada por sala ingressada.
- A sala ativa para comandos é selecionada explicitamente.
- Uma única transmissão de microfone pode estar ativa por terminal.
- A sala à qual a transmissão pertence fica registrada em `microphoneRun`.
- A sequência e o timestamp de áudio são mantidos por sala, evitando misturar a linha temporal de streams diferentes.
- Os buffers de jitter são isolados por sala e limitados por configuração.
- Cada sala utiliza decoder Opus próprio; os decoders não são compartilhados entre salas.
- A saída de áudio é única e recebe a mistura dos frames disponíveis.

### 9.5 Limites de escala

O estado do event bus, AudioHub, participações, sessões e floor leases é local ao processo. A persistência PostgreSQL dos IDs das salas não transforma esse estado em distribuído.

Se duas instâncias do servidor forem executadas sem coordenação adicional, elas não compartilharão automaticamente conexões, participantes, leases ou eventos. Escala horizontal exige decisões separadas para:

- consistência e atomicidade do floor control;
- roteamento de mídia entre instâncias;
- distribuição de eventos;
- afinidade ou roteamento das conexões;
- expiração e recuperação após falha de nó.

---

## 10. API HTTP e dashboard

### 10.1 Endpoints HTTP implementados

O servidor HTTP atual registra health check, API de salas e WebSocket no mesmo router.

| Método | Endpoint | Finalidade | Resposta de sucesso |
|---|---|---|---|
| `GET` | `/health` | Health check básico do processo. | `200 OK` |
| `POST` | `/api/v1/rooms` | Criar uma sala com ID gerado pelo servidor. | `201 Created` + `Location` |
| `GET` | `/api/v1/rooms` | Listar salas persistidas. | `200 OK` com array JSON |
| `GET` | `/api/v1/rooms/{roomID}` | Consultar uma sala pelo ID. | `200 OK` |
| `DELETE` | `/api/v1/rooms/{roomID}` | Encerrar e remover uma sala vazia. | `204 No Content` |
| `GET` | `/ws` | Upgrade para sessão WebSocket de controle e mídia. | Handshake WebSocket |

A listagem retorna as salas em ordem determinística por ID. Quando não há salas, retorna array vazio (`[]`), não `null`.

### 10.2 Representação de sala

A consulta individual e a listagem utilizam a mesma representação:

```json
{
  "id": "room-uuid",
  "status": "open",
  "participants": [
    "participant-id"
  ],
  "floor": {
    "participant_id": "participant-id",
    "expires_at": "2026-12-07T12:00:30Z"
  }
}
```

`floor` é omitido quando não existe uma concessão ativa. O campo `participants` representa as participações atualmente conhecidas pelo agregado em memória, não um histórico persistido.

O endpoint de encerramento rejeita sala não vazia com conflito. Após encerramento e exclusão, uma consulta posterior pelo ID retorna sala não encontrada.

### 10.3 Erros HTTP

O handler converte erros de aplicação/domínio para respostas JSON com código estável. Entre os casos relevantes:

- `400 Bad Request`: identificador ou comando inválido.
- `404 Not Found`: sala não encontrada.
- `409 Conflict`: sala não vazia.
- `408 Request Timeout`: contexto cancelado ou deadline excedido durante a operação.
- `500 Internal Server Error`: falha não classificada como erro de entrada ou domínio.

Não expor detalhes internos ou credenciais na resposta pública.

### 10.4 Evolução da API

Os itens abaixo ainda não devem ser apresentados como implementados:

- autenticação/autorização administrativa;
- overview do servidor;
- listagem de conexões;
- filtros por status, paginação e ordenação customizada;
- métricas operacionais;
- eventos administrativos por SSE ou WebSocket separado.

### 10.5 Dashboard

O dashboard será uma aplicação TanStack Start, React e TypeScript. Deverá consumir a API Go por cliente HTTP tipado e manter separação do plano de mídia.

Features futuras possíveis:

- `overview`: visão geral do servidor;
- `rooms`: salas e participantes;
- `connections`: conexões ativas;
- `transmissions`: estado/eventos recentes de PTT, sem armazenar áudio;
- `settings`: configurações administrativas.

O scaffold atual em `apps/dashboard` não implementa essas telas. Polling HTTP é uma opção inicial; SSE ou outro canal administrativo só deve ser adicionado se o polling não atender aos requisitos observados.

---

## 11. Segurança e limites atuais

A autorização de transmissão no servidor é baseada na participação registrada na sala e na validade do floor lease. Isso protege o caminho de mídia contra participantes não registrados ou sem concessão válida, mas não substitui autenticação de identidade.

### 11.1 Implementado no caminho de mídia

- Validação de que a sessão está registrada na sala.
- Validação de lease ativo para autorização de áudio.
- Validação do `RoomID` V2 contra o estado transmissor da sessão.
- Limites de tamanho de mensagens.
- Validação do envelope e rejeição de mensagens malformadas.
- Isolamento do fan-out por sala.

### 11.2 Pendências de segurança antes de implantação exposta

- Autenticar usuários ou dispositivos antes de permitir participação em salas.
- Definir autorização explícita para criar, listar, consultar e encerrar salas.
- Proteger a API administrativa com autenticação e autorização próprias.
- Usar WSS/TLS fora de ambiente local confiável.
- Definir política de CORS/Origin adequada ao dashboard e aos clientes.
- Aplicar limites de taxa para eventos de controle e requisições HTTP.
- Definir rotação, expiração e armazenamento seguro de credenciais.
- Não registrar tokens, segredos ou payloads de áudio.
- Não aceitar `room_id`, `participant_id`, `speaker_id` ou permissões informadas pelo cliente como prova de identidade ou autorização.

As variáveis presentes em `.env.example` são configuração de desenvolvimento; a presença de uma variável de token no exemplo não significa que autenticação esteja efetivamente conectada aos handlers atuais. Verificar o código de composição e os middlewares antes de considerar essa capacidade concluída.

---

## 12. Observabilidade e métricas

O MVP deve ser diagnosticável sem capturar ou armazenar áudio. No estado atual há logs de inicialização, falhas e eventos operacionais básicos; uma camada padronizada de métricas Prometheus e logs estruturados ainda é evolução planejada.

### 12.1 Eventos úteis para logs

- conexão aceita, encerrada ou recusada;
- entrada e saída de sala;
- concessão, renovação, liberação ou expiração do floor;
- encerramento inesperado de sessão;
- erro de protocolo;
- falha de entrega e saturação de fila;
- erro de captura, reprodução ou codec.

Incluir IDs de sala e participação quando disponíveis. Nunca incluir tokens, segredos ou bytes de áudio.

### 12.2 Métricas candidatas

As seguintes métricas são propostas; não presumir que já estejam instrumentadas:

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

Medir latência percebida em testes ponta a ponta, desde a captura até a reprodução. Não confundir tempo de processamento do servidor com latência total da rede.

### 12.3 Capacidade e metas

Não definir capacidade máxima de conexões com base apenas em estimativas. Criar benchmarks e testes de carga variando:

- conexões simultâneas;
- quantidade de salas;
- quantidade de ouvintes por sala;
- taxa de mensagens por segundo;
- quantidade de transmissores ativos (um por sala);
- clientes lentos e congestionamento;
- CPU, memória, filas e latência.

Uma meta de latência p95 pode ser definida após medições em LAN e redes reais. Não tratar metas experimentais como SLO validado.

---

## 13. Estratégia de testes

A arquitetura deve permitir testar regras sem microfone, alto-falante, servidor real ou banco de dados real. Adaptadores devem ter testes próprios e integração controlada.

### 13.1 Domínio e aplicação do servidor

Cobrir, no mínimo:

- sala não concede dois floors simultâneos;
- participante fora da sala não solicita floor;
- participante sem lease válido não publica áudio;
- liberação atua sobre o lease correto;
- saída do participante libera seu floor;
- lease expirado não autoriza novas mensagens;
- solicitações concorrentes produzem no máximo um vencedor;
- operações respeitam cancelamento de contexto.

### 13.2 Multi-room no servidor

Cobrir:

- uma conexão pode entrar em várias salas;
- a mesma sala não pode ser adicionada duas vezes à sessão;
- cada sala possui participação e inscrição de eventos independentes;
- a conexão só transmite em uma sala por vez;
- PTT concedido em uma sala não autoriza áudio de outra;
- V2 encaminha pacote somente para participantes da sala indicada e validada;
- participante de outra sala não recebe o áudio;
- saída de uma sala não remove a participação nas demais;
- desconexão limpa participações e leases de todas as salas.

### 13.3 Terminal

Cobrir:

- registry adiciona, lista, seleciona e remove salas;
- não permite remover sala com transmissão ativa;
- não permite transmitir em duas salas ao mesmo tempo;
- lease é renovado e interrompido durante liberação;
- transmissor inclui `RoomID` em cada frame V2;
- buffers de jitter são independentes por sala;
- decoders Opus são independentes por sala;
- mixagem soma frames disponíveis e limita valores para `int16`;
- encerramento do microfone fecha recursos e tenta finalizar o talkspurt.

### 13.4 Protocolo

- round-trip de mensagens JSON de controle;
- V1 e V2 de áudio;
- `RoomID` vazio, inválido, UTF-8 inválido e acima do limite;
- magic, versão, tipo, flags e comprimentos inválidos;
- payload truncado ou excedendo os limites;
- sequência, timestamp e flags de talkspurt;
- fuzz tests dos parsers binários e JSON.

### 13.5 Repositórios e API HTTP

- criação, leitura, listagem ordenada e exclusão em memória;
- persistência e reconstrução dos agregados PostgreSQL;
- reutilização dos agregados em cache;
- listagem vazia e contexto cancelado;
- `GET /api/v1/rooms` retorna array ordenado e `[]` quando vazio;
- criação, consulta e encerramento de sala;
- rejeição de exclusão de sala não vazia;
- códigos HTTP e JSON de erro.

### 13.6 Testes ponta a ponta manuais

Cenário multi-room mínimo:

1. Iniciar PostgreSQL e servidor.
2. Iniciar três terminais.
3. Terminal A ingressa nas salas 1 e 2.
4. Terminal B ingressa somente na sala 1.
5. Terminal C ingressa somente na sala 2.
6. Terminal A seleciona sala 1, solicita PTT e transmite microfone.
7. Confirmar que B recebe o áudio e C não.
8. Terminal A libera PTT, seleciona sala 2 e transmite novamente.
9. Confirmar que C recebe o áudio e B não.
10. Verificar os eventos de concessão, renovação, liberação e saída.

Repetir com dois transmissores distintos em salas diferentes para validar que o floor é exclusivo por sala, não global ao servidor.

### 13.7 Qualidade no desenvolvimento/CI

Comandos Go utilizados no projeto:

```bash
gofmt -w <arquivos.go>
go test ./...
go test -race ./...
go vet ./...
make build
```

Comandos de conveniência disponíveis no Makefile incluem `make fmt`, `make test`, `make test-race`, `make vet`, `make check`, `make build` e `make clean`.

A aplicação dashboard ainda não possui uma suíte funcional completa. Quando for implementada, adicionar lint, typecheck, testes e build com Bun aos fluxos de CI.

---

## 14. Estado e plano de implementação

As fases abaixo registram o estado atual e os próximos incrementos. Uma fase parcialmente concluída não deve ser descrita como finalizada por completo.

### Fase 1 — Fundação do monorepo

**Estado: base implementada.**

- Módulo Go na raiz.
- Estrutura de servidor e terminal.
- Makefile e Bun para dependências JavaScript.
- Comandos de build e testes Go.
- Diretórios reservados para contratos e dashboard.

**Pendências:** amadurecer CI e completar os contratos externos quando o dashboard começar a consumir a API.

### Fase 2 — Domínio e floor control

**Estado: implementada no fluxo atual.**

- Entidades de sala, participante e floor lease.
- Casos de uso de entrada, saída, solicitação, renovação, liberação e autorização.
- Testes de domínio, aplicação, concorrência e expiração.

### Fase 3 — Protocolo e servidor WebSocket

**Estado: implementada.**

- Mensagens de controle JSON.
- Envelope binário de áudio V1/V2.
- Gateway WebSocket.
- Controle de sessões multi-room.
- Validação do lease e fan-out por sala.
- Filas e conexões com limites definidos nos adaptadores.

### Fase 4 — Codec e áudio no terminal

**Estado: implementada e validada manualmente.**

- Captura PCM com `malgo`.
- Codificação/decodificação Opus com `gopus`.
- Saída PCM com `oto`.
- Transmissão do microfone e reprodução.
- Buffers de jitter e playback por sala.
- Mixagem de áudio recebido de múltiplas salas.

**Pendências:** validar mais sistemas operacionais, dispositivos e hardware Raspberry Pi.

### Fase 5 — Persistência e API de salas

**Estado: persistência dos IDs e API básica implementadas.**

- Repositório PostgreSQL para identificadores de salas.
- Migração de criação da tabela de salas.
- `POST /api/v1/rooms`.
- `GET /api/v1/rooms`.
- `GET /api/v1/rooms/{roomID}`.
- `DELETE /api/v1/rooms/{roomID}`.
- `GET /health`.

**Limite:** participantes, leases, sessões e eventos continuam em memória.

**Pendências:** autenticação/autorização administrativa e evolução dos contratos de gestão.

### Fase 6 — Dashboard

**Estado: planejada; scaffold inicial.**

- Implementar cliente HTTP tipado.
- Criar listagem e detalhes de salas.
- Exibir participantes e estado de transmissão disponível pela API.
- Adicionar polling ou canal administrativo quando necessário.
- Proteger operações administrativas.

### Fase 7 — Observabilidade e endurecimento

**Estado: parcial / planejada.**

- Padronizar logs e motivos de encerramento.
- Adicionar métricas e benchmarks.
- Testar carga, clientes lentos, desconexões e concorrência.
- Medir latência ponta a ponta e consumo de recursos.
- Documentar build e execução nos sistemas operacionais suportados.
- Realizar teste em Raspberry Pi e registrar resultados.
- Validar TLS, autenticação e autorização antes de implantação exposta.

---

## 15. Regras para futuras contribuições e LLMs

Esta seção deve ser lida antes de implementar novas funcionalidades ou alterar arquitetura.

### 15.1 Regras obrigatórias

1. **Preservar os limites de dependência.** Domínio não importa bibliotecas de infraestrutura.
2. **Não colocar regra de negócio em handlers.** Handlers adaptam protocolos para casos de uso.
3. **Não transmitir PCM pela rede.** O plano de mídia transporta pacotes Opus, salvo decisão arquitetural formal.
4. **Não usar JSON/Base64 para áudio.** Áudio é mensagem WebSocket binária.
5. **Não decodificar/transcodificar no servidor no fluxo normal.** O servidor valida e encaminha os bytes Opus.
6. **Não confiar no cliente para decidir quem fala.** O servidor valida participação, sala e floor lease.
7. **Manter exclusividade de transmissão por conexão terminal.** Um terminal pode participar de várias salas, mas transmite em uma só por vez.
8. **Isolar estado de mídia por sala.** Buffers, decoders, sequência, timestamp e encaminhamento não devem vazar entre salas.
9. **Não compartilhar instâncias mutáveis de encoder/decoder entre streams ou goroutines.**
10. **Não fazer I/O de rede no callback do dispositivo de áudio.** Usar filas limitadas e processamento assíncrono.
11. **Não criar filas ilimitadas.** Toda fila de áudio deve ter capacidade e política de saturação definidas.
12. **Distinguir persistência de sala de estado de sessão.** IDs de sala persistem; participantes e leases atualmente não.
13. **Não introduzir Redis, NATS ou cluster sem requisito comprovado.** Primeiro medir os limites da instância única.
14. **Não acoplar dashboard ao WebSocket de áudio.** Dashboard usa a API HTTP administrativa.
15. **Não adicionar interfaces genéricas sem motivo concreto.** Portas devem refletir necessidades reais do consumidor.
16. **Manter contratos versionados.** Alterações incompatíveis exigem versão nova ou migração explícita.
17. **Adicionar testes ao alterar domínio, protocolo, persistência ou concorrência.**
18. **Atualizar fakes e mocks quando uma interface mudar.** A compilação de testes deve ser mantida como parte da alteração.
19. **Medir antes de otimizar ou afirmar capacidade de conexões.**
20. **Documentar o estado real.** Marcar explicitamente o que está implementado, parcial ou planejado.

### 15.2 Como adicionar um novo dispositivo de áudio

1. Implementar a porta `AudioInput` e/ou `AudioOutput` em um novo adaptador.
2. Preservar o contrato PCM (sample rate, canais, formato e duração de frame).
3. Tratar start, cancelamento, erro e close corretamente.
4. Criar testes do adaptador e testar no dispositivo físico.
5. Registrar o adaptador no ponto de composição (`cmd/terminal`) por configuração quando essa opção existir.
6. Não alterar casos de uso PTT se o contrato da porta continuar válido.

Exemplo futuro: implementar uma entrada PTT via GPIO para botão físico no Raspberry Pi, mantendo a aplicação independente do hardware.

### 15.3 Como adicionar uma nova capacidade ao multi-room

1. Definir se a mudança pertence ao estado da sessão, ao estado de uma sala ou ao estado global do terminal.
2. Manter `roomID` explícito em mensagens e operações que possam abranger várias salas.
3. Preservar a regra de uma única sala transmissora por conexão terminal.
4. Isolar recursos e assinaturas por sala.
5. Adicionar testes para duas salas distintas e para a tentativa de cruzar estado entre elas.
6. Verificar cleanup de saída de sala e desconexão da sessão inteira.

### 15.4 Como substituir o transporte

1. Definir o requisito medido que o WebSocket não atende.
2. Implementar novo adaptador da porta de transporte sem alterar casos de uso.
3. Preservar semântica de sala, participação, floor, lease, sequência, timestamp e encerramento.
4. Criar testes de contrato equivalentes para ambos os transportes.
5. Comparar latência, CPU, memória, perda e complexidade operacional.

### 15.5 Como habilitar múltiplas instâncias do servidor

1. Confirmar a necessidade por teste de carga ou disponibilidade.
2. Definir consistência e atomicidade necessárias para floor control.
3. Implementar coordenação compartilhada para participações, leases e eventos.
4. Definir roteamento de áudio entre nós e afinidade das conexões.
5. Testar expiração de lease, falha de nó, reconexão e duplicidade de eventos.
6. Documentar garantias de consistência e modos de falha.

### 15.6 Formato de uma decisão arquitetural

Decisões que alterem protocolos, limites de módulos, persistência, segurança ou topologia devem ser registradas em `docs/architecture/ADR-NNN-titulo.md`, contendo:

- contexto e problema;
- requisitos e restrições;
- opções consideradas;
- decisão escolhida;
- consequências positivas e negativas;
- plano de migração, quando houver.

Não reescrever o documento para esconder decisões antigas: registrar a mudança e atualizar o status das decisões afetadas.

---

## 16. Referências técnicas

- [RFC 6716 — Definition of the Opus Audio Codec](https://www.rfc-editor.org/rfc/rfc6716.html)
- [RFC 7587 — RTP Payload Format for the Opus Speech and Audio Codec](https://www.rfc-editor.org/rfc/rfc7587.html)
- [coder/websocket — Go WebSocket library](https://github.com/coder/websocket)
- [gopus — Go Opus codec](https://github.com/thesyncim/gopus)
- [malgo — Go bindings for miniaudio](https://github.com/gen2brain/malgo)
- [oto — Go audio output](https://github.com/ebitengine/oto)
- [pgx — PostgreSQL driver and toolkit for Go](https://github.com/jackc/pgx)
- [TanStack Start — Documentation](https://tanstack.com/start/latest/docs/framework/react/overview)
- [Bun — Documentation](https://bun.sh/docs)

---

## 17. Resumo executivo

O LinkPTT possui um caminho funcional de comunicação PTT entre servidor Go e terminais Go. O terminal pode ingressar em várias salas pela mesma conexão WebSocket, selecionar uma delas para transmitir e receber áudio das salas em que participa. Cada sala possui estado de participação, floor e roteamento isolados; a transmissão de um terminal permanece exclusiva a uma sala por vez.

O terminal captura PCM, codifica Opus e envia mensagens WebSocket binárias. O envelope V2 inclui `RoomID`, permitindo ao servidor validar e encaminhar o áudio para os participantes corretos. O terminal mantém buffers de jitter e decoders independentes por sala e combina os frames recebidos em sua saída de áudio.

O servidor persiste os identificadores das salas no PostgreSQL. Participantes, conexões, leases, inscrições e fan-out permanecem em memória e são recriados após reinicialização. A API HTTP oferece health check e operações de criação, listagem, consulta e encerramento de salas. O dashboard ainda está planejado.

A regra arquitetural mais importante é: **o domínio conhece salas, participantes e regras de floor control; a aplicação orquestra casos de uso; os adaptadores conhecem hardware, codec, rede, HTTP e banco de dados.** O servidor controla autorização e roteamento; o terminal controla captura, codificação, decodificação e reprodução; o dashboard futuro administra por HTTP e não participa do plano de mídia.

Essa separação preserva um MVP executável e testável, com pontos de extensão explícitos para autenticação, dashboard, observabilidade, novos dispositivos, transporte alternativo, persistência adicional e escala horizontal.
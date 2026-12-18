# Arquitetura — LinkPTT

> Documento de referência arquitetural do LinkPTT. Deve ser consultado antes de implementar funcionalidades ou alterar limites entre módulos. Também serve como contexto para desenvolvedores e ferramentas de IA que contribuam com o projeto.
>
> **Status:** MVP funcional em evolução. Comunicação PTT, operação multi-room, gravações, API HTTP, dashboard, autenticação OIDC/JWT pelo Fieldlink Identity e gestão de organizações estão implementados. Administração global de salas com metadados e tokens opacos revogáveis para terminais Go são os próximos incrementos.
>
> **Última revisão:** 2026-12-18.
>
> **Branch de referência:** `feat/identity-authentication`.
>
> **Princípio central:** manter regras de domínio independentes de rede, hardware e persistência; validar o comportamento com testes; distinguir explicitamente capacidades implementadas, limitações atuais e decisões planejadas.

---

## 1. Visão do produto

O LinkPTT implementa comunicação de voz half-duplex no estilo rádio comunicador. Um terminal entra em uma ou mais salas, solicita o direito de falar em uma sala selecionada, recebe uma concessão temporária (*floor lease*), captura áudio enquanto transmite e envia pacotes Opus ao servidor.

O servidor valida participação, sala e concessão antes de encaminhar o pacote aos demais participantes da mesma sala. Transmissões autorizadas também são registradas pelo serviço de gravação.

### 1.1 Aplicações e responsabilidades

1. **PTT Server (Go).** Mantém conexões WebSocket, sessões e participantes por sala, coordena o direito de fala, valida e encaminha mídia, grava transmissões autorizadas, persiste salas, organizações e metadados de gravações no PostgreSQL e expõe endpoints HTTP autenticados.

2. **PTT Terminal (Go).** Aplicação de linha de comando que conecta ao servidor, participa de várias salas pela mesma conexão WebSocket, permite selecionar a sala de transmissão, captura PCM, codifica Opus, transmite e reproduz áudio. Possui heartbeat e reconexão automática com restauração das salas desejadas. Atualmente recebe um Access Token JWT do Fieldlink Identity pela variável `LINKPTT_ACCESS_TOKEN`.

3. **Dashboard (TanStack Start, React e TypeScript).** Possui visão geral, gerenciamento básico de salas, participantes, histórico de gravações e páginas de organizações. A integração OAuth/OIDC autentica o dashboard. A tela de monitoramento operacional ainda é um placeholder.

4. **Fieldlink Identity.** Provedor externo de identidade. Mantém cadastro, senha, sessões e autenticação dos usuários. O LinkPTT valida os Access Tokens emitidos pelo Identity e não armazena senhas de usuários.

### 1.2 Capacidades implementadas

- Comunicação de voz half-duplex usando Opus e mensagens binárias WebSocket.
- Controle de fala por sala, com no máximo um transmissor ativo em cada sala.
- Uma conexão terminal pode participar de múltiplas salas simultaneamente e transmitir em somente uma sala por vez.
- Áudio recebido separado por sala, com buffers de jitter, decodificação independente e mixagem na saída do terminal.
- Envelope binário V2 com `RoomID`, utilizado no roteamento e na validação do áudio.
- Floor lease com duração limitada e renovação automática pelo terminal.
- Gravação de transmissões autorizadas em OGG/Opus.
- Metadados das gravações persistidos no PostgreSQL e arquivos no filesystem.
- Cada gravação registra o `user_id` (subject `sub` do Identity) associado à sessão WebSocket que iniciou a transmissão.
- API HTTP para criar, listar, consultar e encerrar salas.
- API HTTP autenticada para consultar gravações e acessar o áudio.
- Autenticação de Access Tokens do Fieldlink Identity em todas as rotas `/api/*` e no endpoint `/ws`; `/health` permanece público.
- Verificação OIDC/JWT usando Discovery e JWKS, assinatura EdDSA, issuer, audience, expiração, tipo `at+jwt` e scope `linkptt:access`.
- Propagação do subject validado para o contexto da aplicação e para as participações WebSocket.
- Gestão de organizações e membros com papéis `owner`, `admin`, `operator` e `viewer`.
- Dashboard com overview, salas, participantes, gravações e organizações.
- Heartbeat WebSocket Ping/Pong no terminal.
- Reconexão automática com backoff exponencial e jitter.
- Restauração das salas desejadas após uma nova conexão.
- Testes unitários, testes de integração de adaptadores e verificações com detector de condições de corrida.

### 1.3 Fora do escopo atual ou ainda planejado

- Vídeo, compartilhamento de tela e chamadas full-duplex.
- Transcrição e análise automática do conteúdo das gravações.
- Criptografia ponta a ponta (E2EE).
- Administração global de salas baseada em uma lista simples de administradores do LinkPTT.
- Edição de metadados de sala (nome e descrição), arquivamento lógico e descoberta de salas permitidas por usuário/dispositivo.
- Tokens opacos de dispositivo com escopo de uma ou mais salas, expiração e revogação imediata.
- Autorização de cada operação WebSocket, mídia e gravação pelo escopo do token ou pelas permissões do usuário.
- Autorização de gravações pelo escopo de salas permitido, sem restringir a autoria da transmissão.
- Persistência de participantes, conexões, sessões e floor leases.
- Histórico geral de eventos e auditoria administrativa completa.
- Cluster distribuído, balanceamento de salas entre processos e coordenação distribuída de floor control.
- Métricas Prometheus, alertas e monitoramento operacional completo.

### 1.4 Direção aprovada para salas, usuários e dispositivos

A evolução da autorização operacional seguirá um modelo simples, sem substituir nem remover o módulo de organizações existente:

- **Fieldlink Identity continua sendo a fonte de identidade humana.** O usuário se cadastra e mantém sua senha no Identity. O LinkPTT não recebe nem armazena essa senha.
- **Usuário do terminal TS:** autentica via OIDC com sua conta do Identity. O backend usa o subject (`sub`) como identificador estável e retorna somente as salas permitidas àquela identidade.
- **Administrador global do LinkPTT:** pode criar, editar e arquivar salas e emitir/revogar tokens de dispositivo. A primeira implementação poderá usar uma configuração de subjects administradores, por exemplo `LINKPTT_ADMIN_USER_IDS`, sem criar outra hierarquia de papéis para administrar salas.
- **Token de dispositivo Go:** credencial opaca, vinculada a um usuário do Identity e a uma ou mais salas. O próprio token identifica o usuário e define o escopo de salas permitido ao terminal.
- **Terminal Go:** usa o token como configuração de acesso, descobre as salas autorizadas e entra nelas automaticamente, preservando o comportamento multi-room existente.
- **Separação de privilégios:** um token de dispositivo concede participação operacional apenas nas salas listadas. Nunca concede poderes administrativos para criar, editar ou arquivar salas, nem criar ou revogar tokens.
- **Organizações:** permanecem implementadas e inalteradas nesta etapa. O novo modelo de salas e tokens não depende de uma organização; eventual integração poderá ser avaliada futuramente.

Política inicial proposta para salas:

- Para um usuário TS autenticado pelo Identity, as salas disponíveis serão a união das salas associadas aos tokens ativos vinculados ao seu `user_id`.
- Para um terminal Go, serão permitidas somente as salas vinculadas ao token específico apresentado na conexão.
- **Gravações:** qualquer usuário ou terminal que tenha acesso a uma sala poderá listar, consultar, reproduzir e baixar todas as gravações daquela sala, independentemente de quem realizou a transmissão. A permissão é determinada pela sala autorizada, não pelo `user_id` que consta na gravação.
- O `user_id` persistido na gravação identifica o autor da transmissão para auditoria, histórico e identificação do participante; não é um filtro de propriedade nem limita a reprodução.
- Revogar um token remove a concessão daquele token. Se outro token ativo do mesmo usuário conceder a mesma sala, a identidade humana ainda poderá continuar acessando a sala e suas gravações.
- A autorização será verificada no servidor. Conhecer ou enviar um `room_id` não constitui prova de permissão.

---

## 2. Decisões arquiteturais atuais

A tabela distingue o comportamento presente do objetivo futuro.

| Área | Decisão / estado atual | Observação |
|---|---|---|
| Backend | Go | Um módulo Go na raiz do monorepo. |
| Terminal | Go | Executável separado em `cmd/terminal`. |
| Dashboard | TanStack Start + React + TypeScript | MVP funcional; monitoramento ainda é placeholder. |
| Transporte em tempo real | WebSocket | Endpoint `/ws`; o terminal pode utilizar `ws://` ou `wss://`. |
| Controle WebSocket | JSON UTF-8 em mensagens de texto | Envelope versionado, versão de controle 1. |
| Mídia WebSocket | Mensagens binárias com pacotes Opus | Envelope binário V1 e V2; V2 inclui `RoomID`. |
| Codec | `github.com/thesyncim/gopus` | Adaptador em `internal/terminal/adapters/audio/opus`. |
| Captura de áudio | `github.com/gen2brain/malgo` | Adaptador baseado em miniaudio. |
| Reprodução de áudio | `github.com/ebitengine/oto/v3` | Saída PCM no terminal. |
| WebSocket Go | `github.com/coder/websocket` | Utilizado pelo servidor e cliente terminal. |
| Persistência | PostgreSQL via `pgx/v5` + filesystem | PostgreSQL persiste salas, organizações, membros e metadados de gravação; arquivos de áudio ficam no filesystem. |
| Estado de sessão | Memória do processo | Participantes, conexões e leases não são persistidos. |
| Duração padrão do floor lease | 30 segundos | Configurada em `cmd/server/dependencies.go`. |
| Distribuição de mídia | Fan-out em memória por sala | Adequado a uma única instância do servidor. |
| Gravações | OGG/Opus por transmissão PTT | Uma gravação lógica é associada a cada novo lease concedido. |
| Diretório de gravações | `LINKPTT_RECORDINGS_DIR` | Default: `./.data/recordings`. |
| Heartbeat do terminal | WebSocket Ping/Pong | Ping a cada 40 segundos e timeout de 10 segundos para Pong. |
| Reconexão do terminal | Supervisor com backoff exponencial e jitter | Tentativas indefinidas enquanto o processo estiver ativo. |
| Identidade humana | Access Token OIDC/JWT do Fieldlink Identity | Já validado no middleware HTTP/WebSocket. |
| Scope OIDC exigido | `linkptt:access` | Validado pelo verificador de Access Token. |
| Credencial atual do terminal Go | JWT do Identity | Configurada em `LINKPTT_ACCESS_TOKEN`; token opaco `lptt_...` ainda não existe. |
| Autorização de sala | Parcial | A autenticação existe; a política global de administrador e o escopo multi-room por usuário/token ainda serão implementados. |
| Metadados atuais de sala | ID e data de criação | Nome, descrição e arquivamento lógico ainda não existem. |
| Organizações | PostgreSQL + domínio e casos de uso próprios | Gestão atual de organizações/membros permanece independente desta evolução. |
| JavaScript package manager | Bun | O projeto mantém `bun.lock`. |
| Versão Go do módulo | Go 1.27.4 | Conforme `go.mod`. |

### 2.1 Parâmetros de áudio

Parâmetros utilizados pela implementação atual:

- Sample rate: **48 kHz**.
- Canais: **mono**.
- PCM: **signed 16-bit little-endian (S16LE)**.
- Frame de áudio: **20 ms**.
- Amostras por frame mono: `48.000 × 0,020 = 960`.
- Bitrate padrão do encoder: **32 kbit/s**.
- Encoder de voz: configuração Opus para voz/VoIP com DTX habilitado pelo construtor `NewVoiceEncoder`.

Esses parâmetros são defaults da implementação, não uma promessa de qualidade ou latência em toda rede ou dispositivo.

O servidor não codifica nem decodifica Opus no fluxo normal de distribuição. O terminal codifica antes do envio e decodifica após o recebimento. O servidor valida o envelope, a sala, a participação, a concessão de fala e os limites da mensagem; depois encaminha os bytes binários aos destinatários da sala.

A gravação é uma responsabilidade separada do caminho de distribuição: para registrar o áudio, o servidor decodifica os pacotes Opus autorizados e produz um arquivo OGG/Opus.

### 2.2 Persistência e ciclo de vida do estado

O PostgreSQL persiste atualmente:

- Identificadores das salas e suas datas de criação.
- Metadados das gravações de transmissão, incluindo `user_id`.
- Organizações, membros, papéis e estados das associações.

Migrações atuais em `migrations/server`:

- `000001_create_rooms`
- `000002_create_transmission_recordings`
- `000003_add_user_id_to_transmission_recordings`
- `000004_create_organizations`

O agregado `domain.Room` mantém em memória:

- Participantes atualmente conectados.
- Floor lease atualmente ativo, quando existe.
- Estado de fechamento do agregado.

O repositório PostgreSQL mantém um cache de agregados `Room` no processo para que consultas repetidas reutilizem a mesma instância e preservem o estado volátil enquanto o processo estiver ativo.

**Consequência importante:** após reiniciar o servidor, os IDs das salas continuam no banco, mas os agregados são reconstruídos sem participantes e sem floor lease. Participantes, conexões, leases, inscrições de eventos e roteamento de áudio não são restaurados do PostgreSQL.

Os metadados das gravações concluídas continuam disponíveis desde que o banco e os arquivos de áudio sejam preservados. O `user_id` já é persistido nos metadados e identifica quem transmitiu. Os endpoints ainda precisam verificar se o solicitante possui acesso à sala da gravação; não haverá filtro de propriedade por autor.

As tabelas de organizações e membros também são persistidas. Elas permanecem ativas e não serão removidas pela simplificação proposta para salas e tokens.

A persistência atual não deve ser descrita como persistência completa de sessões ou do estado de comunicação.

### 2.3 Gravação de transmissões

A gravação é integrada ao ciclo de vida do floor lease.

- Quando um novo lease é concedido, `RecordingService` cria os metadados da gravação no PostgreSQL.
- Uma solicitação repetida que reutilize o lease existente não cria uma segunda gravação.
- O arquivo e o stream OGG/Opus são inicializados sob demanda quando chega o primeiro frame autorizado.
- Uma transmissão sem frames de áudio termina com status `no_audio`.
- O áudio é armazenado em OGG/Opus mono a 48 kHz.
- Intervalos DTX são reconstruídos como silêncio com base nos timestamps, limitados pela configuração do serviço.
- A gravação é finalizada na liberação ou expiração do lease, quando o participante sai da sala ou quando a sessão WebSocket é encerrada.
- Falhas de gravação são registradas, mas não bloqueiam por si só o fan-out do áudio autorizado.

Os estados possíveis incluem:

| Status | Significado |
|---|---|
| `recording` | Gravação iniciada, ainda não finalizada. |
| `completed` | Arquivo de áudio finalizado e disponível. |
| `no_audio` | Lease existiu, mas nenhum frame de áudio foi recebido. |
| `incomplete` | Houve falha durante a gravação ou finalização. |
| `failed` | A gravação não pôde ser inicializada ou concluída. |

Metadados são persistidos no PostgreSQL. Os arquivos ficam em `LINKPTT_RECORDINGS_DIR`, cujo default é `./.data/recordings`.

Backup e restauração precisam preservar banco e arquivos. Preservar somente um deles não é suficiente para recuperar integralmente as gravações.

### 2.4 Dependências nativas e hardware

Os adaptadores de áudio isolam as bibliotecas externas das regras de aplicação.

- `malgo` utiliza miniaudio para captura.
- `oto` fornece a saída de áudio.
- `gopus` realiza codificação e decodificação Opus.

A compatibilidade de build e execução depende do sistema operacional, arquitetura e bibliotecas exigidas pelas dependências escolhidas.

Raspberry Pi e outros alvos ARM devem ser validados com compilação e teste no hardware ou em uma toolchain compatível. Não presumir cross-compilation funcional sem essa validação.

---

## 3. Princípios de arquitetura e SOLID

O projeto utiliza arquitetura hexagonal (*Ports and Adapters*) e casos de uso explícitos. SOLID orienta a organização, mas não justifica criar interfaces para cada struct nem camadas sem responsabilidade própria.

### 3.1 Single Responsibility Principle (SRP)

Cada componente deve ter uma razão principal para mudar:

- Captura de áudio não conhece WebSocket.
- Codec não conhece teclado, salas ou autenticação.
- Cliente WebSocket transporta mensagens; não decide quem tem direito de falar.
- `ConnectionSupervisor` administra o ciclo de vida das conexões; não implementa regras de floor control.
- Handler WebSocket traduz mensagens e orquestra casos de uso.
- Repositório persiste ou recupera dados; não decide política de transmissão.
- `RecordingService` coordena a gravação; não assume a responsabilidade pelo fan-out.
- Verificador de identidade valida credenciais; políticas de autorização decidem o que a identidade pode fazer.
- Dashboard consome API e não implementa o roteamento de áudio.

### 3.2 Open/Closed Principle (OCP)

O comportamento central deve ser extensível por implementações de portas sem modificar regras de negócio já testadas.

Exemplos atuais e extensões possíveis:

- `AudioInput`: adaptador `malgo` atual; outro dispositivo ou GPIO pode ser adicionado por outro adaptador.
- `AudioOutput`: adaptador `oto` atual; outra saída pode implementar a mesma porta.
- `AudioEncoder` / `AudioDecoder`: adaptador Opus atual; outra implementação compatível pode ser avaliada.
- `Transport`: WebSocket atual; outro transporte exigiria implementação e testes de contrato equivalentes.
- `Heartbeater`: capacidade opcional para transporte que suporta Ping/Pong.
- `RoomReader` / `RoomCreator` / `RoomDeleter`: repositórios PostgreSQL e memória implementam os contratos exigidos pelos casos de uso.
- Autenticação: o verificador OIDC atual é uma implementação; o futuro autenticador composto poderá reconhecer também tokens opacos de dispositivo.
- Distribuição de áudio: o fan-out atual é local ao processo; uma solução entre instâncias deverá ser introduzida atrás de uma abstração apropriada quando necessária.

### 3.3 Liskov Substitution Principle (LSP)

Qualquer implementação de uma porta deve respeitar o contrato semântico da interface.

Por exemplo, todo `AudioInput` deve entregar frames PCM no formato e cadência contratados, permitir encerramento previsível e não transferir para o consumidor a responsabilidade por recursos internos do dispositivo.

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
- Não chamar uma capacidade de implementada quando ainda estiver somente planejada ou representada por scaffold.

---

## 4. Visão de componentes

### 4.1 Visão geral

```mermaid
flowchart TB
    Identity[Fieldlink Identity / OIDC]
    Dashboard[Dashboard TanStack Start]
    subgraph Terminal[PTT Terminal Go]
        CLI[CLI / Room Registry]
        Supervisor[Connection Supervisor]
        Session[Session + Ping/Pong]
        WSClient[WebSocket Client]
        Capture[malgo Audio Input]
        Encoder[Opus Encoder]
        Buffers[Jitter Buffers por Sala]
        Decoders[Decoders Opus por Sala]
        Mixer[Mixagem PCM]
        Output[oto Audio Output]
        CLI --> Supervisor --> Session --> WSClient
        CLI --> Capture
        Capture --> Encoder --> Session
        Session --> Buffers --> Decoders --> Mixer --> Output
    end

    subgraph Server[PTT Server Go]
        Auth[OIDC Auth Middleware]
        Gateway[WebSocket Gateway]
        Control[Control Handler / Session State]
        Audio[Audio Handler / Authorization]
        Hub[AudioHub por Sala]
        UseCases[Application Use Cases]
        Domain[Room / Participant / FloorLease]
        EventBus[Event Bus por Sala]
        Recording[RecordingService / OGG Opus]
        Files[(Filesystem de áudio)]
        HTTP[HTTP: Health / Rooms / Recordings / Organizations]
        Repositories[PostgreSQL Repositories]
        DB[(PostgreSQL)]
        Auth --> HTTP
        Auth --> Gateway
        Gateway --> Control
        Gateway --> Audio
        Control --> UseCases --> Domain
        Control --> EventBus
        Control --> Recording
        Audio --> UseCases
        Audio --> Recording
        Audio --> Hub
        Recording --> Repositories --> DB
        Recording --> Files
        HTTP --> UseCases
        HTTP --> Repositories
    end

    Identity --> Auth
    WSClient <-->|WebSocket: controle JSON + áudio binário + Ping/Pong| Gateway
    Dashboard -->|OAuth/OIDC| Identity
    Dashboard -->|HTTP JSON / áudio autenticado| HTTP
```

O middleware de autenticação valida o Access Token recebido antes de encaminhar requisições HTTP ou o handshake WebSocket. A configuração do grafo está em `cmd/server/dependencies.go`, `cmd/server/authentication.go` e `cmd/server/main.go`.

O terminal compõe o `ConnectionSupervisor`, a fábrica de sessões, o roteador de sessão e os recursos de áudio em `cmd/terminal/main.go`.

O diagrama representa a arquitetura atual. O futuro autenticador de tokens opacos e a autorização por escopo de salas serão adicionados sem colocar lógica de identidade no domínio de áudio.

### 4.2 Plano de controle e plano de mídia

O protocolo distingue dois tipos de mensagem:

- **Plano de controle:** mensagens WebSocket de texto em JSON para entrada e saída de sala, solicitação, renovação e liberação de PTT e eventos de participantes e concessão.
- **Plano de mídia:** mensagens WebSocket binárias contendo envelope versionado e pacote Opus.

Não transmitir áudio como JSON, Base64 ou strings.

Não aplicar `permessage-deflate` ao payload Opus sem evidência de benefício; o codec já comprime o áudio e compressão adicional pode adicionar custo.

O dashboard usa a API HTTP administrativa. Não deve conectar ao endpoint WebSocket de mídia.

### 4.3 Isolamento por sala

O isolamento multi-room é uma propriedade central do sistema:

- No servidor, cada conexão mantém um mapa de `roomID` para estado de participação (`roomSessionState`).
- Cada estado de sala possui seu `participantID`, lease, assinatura de eventos e rotina de encaminhamento de eventos.
- O `AudioHub` mantém participantes e conexões agrupados por `roomID`.
- No terminal, `terminalRoomRegistry` mantém as salas desejadas, participações e a seleção ativa.
- O terminal mantém jitter buffer e decoder independentes para cada sala.

Nenhum buffer, decoder, assinatura de eventos ou registro de participantes de uma sala deve ser reutilizado implicitamente por outra.

### 4.4 Fluxo de gravação

1. `ControlHandler` recebe uma solicitação PTT.
2. Quando um novo lease é concedido, inicia os metadados da gravação.
3. `AudioHandler` decodifica o envelope do frame e valida sala, participação e lease por meio do caso de uso `AuthorizeAudio`.
4. Depois da autorização, o frame é enviado ao `RecordingService` e ao `AudioHub`.
5. Uma falha de gravação é registrada, mas não substitui a decisão de autorização nem impede automaticamente o encaminhamento do pacote.
6. O serviço mantém a sessão de gravação em memória, identificada pelo lease.
7. Metadados são persistidos no PostgreSQL e o stream OGG/Opus é escrito no filesystem.
8. No encerramento do lease ou da sessão, o stream é finalizado e o artefato é publicado.

O servidor não cria uma gravação separada por frame e não deve gravar áudio não autorizado.

---

## 5. Fluxos PTT e regras de negócio

### 5.1 Inicialização do servidor

1. Ler `LINKPTT_DATABASE_URL` do ambiente.
2. Abrir o pool PostgreSQL e validar a conexão.
3. Construir os repositórios PostgreSQL, o armazenamento de gravações no filesystem e as dependências de aplicação.
4. Construir o event bus, o `AudioHub`, os handlers HTTP/WebSocket e o gateway.
5. Inicializar o verificador de Access Token do Fieldlink Identity usando `LINKPTT_IDENTITY_ISSUER` e `LINKPTT_IDENTITY_RESOURCE`.
6. Registrar `/health` como público e proteger `/api/*` e `/ws` com autenticação.
7. Escutar no endereço definido por `LINKPTT_SERVER_ADDR`; o default atual é `127.0.0.1:8080`.
8. Encerrar o servidor de forma controlada quando receber sinal de interrupção ou término.

O processo não carrega automaticamente um arquivo `.env`. As variáveis devem ser fornecidas pelo ambiente, Compose, gerenciador de processos ou carregadas explicitamente no shell durante desenvolvimento.

### 5.2 Inicialização do terminal

1. Ler o endpoint WebSocket pela flag `-server`; o default atual é `wss://linkptt.fieldlink.net.br/ws`, podendo ser substituído por `ws://127.0.0.1:8080/ws` no desenvolvimento.
2. Ler `LINKPTT_ACCESS_TOKEN` do ambiente. **No código atual, esse valor deve ser um Access Token JWT válido do Fieldlink Identity**, com audience/resource e scope exigidos pelo servidor.
3. Criar uma fábrica de sessões e iniciar o `ConnectionSupervisor`.
4. Cada nova conexão cria uma nova `Session` e envia o bearer token no handshake WebSocket; a Session inicia leitura de mensagens e heartbeat.
5. Inicializar uma única saída de áudio para o ciclo de vida do processo, além dos buffers de jitter e decoders por sala.
6. Quando uma sessão fica disponível, restaurar as salas desejadas.
7. Somente depois da restauração, liberar o roteador para os comandos de rede.
8. Manter a CLI disponível enquanto a conexão estiver indisponível.

**Evolução planejada:** após a implementação dos tokens opacos, o terminal Go usará o mesmo `LINKPTT_ACCESS_TOKEN` com um segredo `lptt_...` emitido pelo Dashboard. O servidor reconhecerá essa credencial, resolverá o subject, o `token_id` e o escopo de salas, e o terminal descobrirá/ingressará automaticamente nas salas concedidas. Não exigir OAuth interativo, senha do Identity ou `room_id` manual na configuração do dispositivo.

### 5.3 Entrada em múltiplas salas

1. O terminal envia `room.join` com o `room_id` desejado.
2. O servidor verifica o estado da sala e executa o caso de uso `JoinRoom`.
3. O servidor gera um `participant_id` para aquela participação, registra a conexão no `AudioHub` da sala e assina os eventos.
4. O servidor responde `room.joined` com `room_id` e `participant_id`.
5. O terminal registra a participação no `terminalRoomRegistry`.
6. O mesmo fluxo pode ser repetido para outras salas sem abrir outra conexão WebSocket.

O `participant_id` é associado à participação daquela conexão em uma sala; não deve ser tratado como identidade de usuário ou dispositivo autenticado.

**Evolução planejada:** antes de executar `JoinRoom`, o servidor também verificará que a sala está ativa e incluída no escopo da identidade/token. A descoberta via `/api/v1/me/rooms` deverá permitir ao terminal preencher sua lista desejada sem configuração manual.

### 5.4 Transmitir áudio em uma sala

1. O operador seleciona a sala com `use <room-id>`.
2. O terminal envia `ptt.request` para a sala selecionada.
3. O servidor verifica se o participante pertence à sala e se o floor está disponível.
4. Se disponível, o servidor cria uma concessão com duração limitada e envia `ptt.granted`; caso contrário, envia uma negação explícita, como `busy`.
5. O terminal inicia a renovação automática do lease por meio de `FloorLeaseKeeper`.
6. O terminal inicia captura PCM e codifica frames de 20 ms em Opus.
7. O terminal envia cada pacote em mensagem WebSocket binária V2, incluindo o `RoomID`.
8. O servidor decodifica o envelope, confirma a sala transmissora da sessão, verifica participação e lease e encaminha o pacote aos demais participantes daquela sala.
9. O terminal interrompe a captura ao executar `mic-stop` ou quando `send-mic` termina.
10. O terminal solicita `ptt.release`; o servidor libera o floor e publica o evento correspondente.
11. O serviço de gravação finaliza o arquivo OGG/Opus e atualiza os metadados.

### 5.5 Recepção simultânea de várias salas

1. A sessão terminal recebe frames binários da conexão WebSocket.
2. O decoder de protocolo identifica o `RoomID` de cada frame V2.
3. `RoomAudioJitterBuffers` encaminha o frame ao buffer da sala correspondente.
4. A cada tick de reprodução, o terminal retira os frames disponíveis dos buffers.
5. `RoomAudioPlayback` usa um decoder Opus específico por sala.
6. Os samples PCM das salas disponíveis são somados e limitados ao intervalo `int16` para evitar overflow (*clipping*).
7. O PCM resultante é enviado uma vez à saída de áudio do terminal.

Se não houver frame disponível de uma sala em um tick, ela não contribui áudio naquele tick.

### 5.6 Regras fundamentais do floor control

- Cada sala possui no máximo um transmissor ativo por vez.
- Salas diferentes podem ter transmissores diferentes simultaneamente.
- Uma conexão terminal pode participar de várias salas, mas pode transmitir em somente uma sala por vez.
- A autoridade sobre o floor é do servidor.
- Toda solicitação deve validar a participação do terminal na sala.
- Todo pacote de áudio recebido deve ser validado contra a sala e o lease ativo do participante.
- Na futura autorização por token, essas verificações também exigirão que a sala pertença ao escopo concedido.
- A renovação automática deve parar quando o lease for liberado, expirar ou apresentar erro.
- O floor deve ser liberado em `ptt.release`, saída da sala, desconexão ou expiração do lease.
- Um terminal não deve retomar transmissão automaticamente após reconexão; deve solicitar um novo floor.
- A política atual é concessão imediata ao primeiro pedido aceito e negação de solicitações concorrentes com floor ocupado. Não há fila de espera implementada.

### 5.7 Ciclo de vida da conexão e reconexão do terminal

O terminal trata cada WebSocket como uma sessão substituível.

1. `ConnectionSupervisor` chama a fábrica de sessões. Falhas de conexão e encerramentos da sessão ativa retornam ao ciclo de tentativa seguinte.
2. A `Session` executa heartbeat WebSocket Ping/Pong a cada 40 segundos, com timeout de 10 segundos.
3. Falhas de leitura ou heartbeat encerram a sessão; o supervisor observa `Session.Done()`.
4. O supervisor tenta novamente indefinidamente enquanto o contexto do processo não for cancelado.
5. O backoff começa em 1 segundo, dobra a cada falha, atinge o teto de 30 segundos e aplica jitter de 20%.
6. Após 30 segundos de conexão estável, a sequência de backoff é reiniciada.
7. Cada reconexão cria uma nova `Session`. A lista de salas desejadas e a sala selecionada são mantidas em memória; o terminal executa `JoinRoom` novamente para cada sala e recebe novos `participant_id`.
8. O `sessionRouter` só libera comandos de rede depois que a restauração das salas termina.
9. Falhas individuais de restauração mantêm a sala desejada para uma tentativa posterior.
10. Ao perder a sessão, o terminal cancela a captura do microfone, interrompe renovadores de lease, invalida IDs e leases locais, limpa buffers/decoders antigos e descarta frames não enviados.
11. O PTT nunca é retomado automaticamente. O operador deve solicitar um novo lease depois que a sala for restaurada.

A lista de salas desejadas existe apenas na memória do processo. Reiniciar o terminal não restaura automaticamente as salas da execução anterior.

**Evolução planejada:** após implementar o token opaco, cada nova conexão deverá validar novamente o token e redescobrir as salas autorizadas. A revogação ou expiração do token deve impedir reconexão e encerrar conexões ainda ativas.

---

## 6. Protocolos WebSocket

### 6.1 Endpoint atual

O endpoint WebSocket do servidor é:

```text
GET /ws
```

O processo Go atende HTTP no endereço de `LINKPTT_SERVER_ADDR`, cujo default é `127.0.0.1:8080`.

No desenvolvimento local:

```text
ws://127.0.0.1:8080/ws
```

Na implantação externa:

```text
wss://linkptt.fieldlink.net.br/ws
```

Na implantação atual, WSS/TLS é terminado no proxy/túnel externo; o servidor Go não configura TLS diretamente.

A flag `-server` do terminal permite selecionar outro endpoint.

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

O cabeçalho fixo da V2 tem 19 bytes, antes do `RoomID` e do payload.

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
6. Encaminhar ao serviço de gravação somente depois da autorização do frame.

O servidor não deve aceitar o `RoomID` de um frame como prova de autorização. Ele é um seletor de roteamento que precisa coincidir com o estado validado pelo servidor.

Para V1, que não carrega `RoomID`, o servidor usa a sala transmissora associada ao estado de controle da sessão. A V2 é o formato usado pelo terminal multi-room.

**Evolução planejada:** a validação do token e de seu escopo de salas será feita antes de admitir `room.join` e será mantida no estado autenticado da sessão. O handler de áudio deve validar o escopo além da participação e do lease.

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

WebSocket normalmente opera sobre TCP. Isso oferece entrega ordenada e retransmissão, mas uma perda de pacote TCP pode atrasar dados posteriores (*head-of-line blocking*).

Não tratar WebSocket como UDP nem supor que pacotes atrasados simplesmente desaparecem.

Mitigações e responsabilidades do MVP:

- Frames curtos de áudio (20 ms).
- Filas de saída limitadas por conexão.
- Backpressure explícita e desconexão controlada de clientes persistentemente lentos.
- Buffers de jitter limitados no terminal.
- Medição futura do tempo em fila e atraso ponta a ponta.

Se testes em redes reais mostrarem que TCP não atende aos requisitos de latência, avaliar outro transporte atrás de uma porta; não improvisar um protocolo UDP dentro do WebSocket.

### 6.8 Heartbeat WebSocket

O heartbeat usa frames de controle nativos do protocolo WebSocket, não mensagens JSON do protocolo LinkPTT.

- O terminal envia Ping periodicamente por meio da porta opcional `ports.Heartbeater`.
- A biblioteca WebSocket trata Pong no nível do transporte.
- Configuração default do terminal: intervalo de 40 segundos e timeout de 10 segundos.
- Se Ping/Pong falhar, a `Session` encerra o transporte e sinaliza `Done`.
- O `ConnectionSupervisor` observa o encerramento e começa a política de reconexão.
- Não existe um protocolo de heartbeat de aplicação separado no servidor.

Não confundir heartbeat com `GET /health`: o primeiro avalia a sessão WebSocket do terminal; o segundo confirma apenas que o handler HTTP de health respondeu.

---

## 7. Organização do monorepo

### 7.1 Estratégia atual

- Um módulo Go na raiz para compartilhar contratos e simplificar testes entre servidor e terminal.
- Bun para instalar e gerenciar dependências JavaScript.
- `Makefile` para tarefas comuns de desenvolvimento e build.
- `pkg/protocol` para contratos Go compartilhados entre servidor e terminal.
- Migrações PostgreSQL em `migrations/server`.
- Executáveis separados, que podem ser compilados e implantados individualmente.

### 7.2 Estrutura atual relevante

```text
linkptt/
├── apps/
│   └── dashboard/
│       ├── src/
│       │   ├── features/
│       │   │   ├── health/
│       │   │   ├── overview/
│       │   │   ├── participants/
│       │   │   ├── recordings/
│       │   │   ├── rooms/
│       │   │   ├── organizations/
│       │   │   └── shared/
│       │   ├── lib/api/
│       │   └── routes/
│       └── Dockerfile
├── cmd/
│   ├── server/
│   │   ├── authentication.go
│   │   ├── dependencies.go
│   │   └── main.go
│   └── terminal/
│       ├── main.go
│       ├── room_state.go
│       ├── room_state_test.go
│       ├── session_router.go
│       └── session_router_test.go
├── internal/
│   ├── server/
│   │   ├── domain/
│   │   ├── application/
│   │   ├── adapters/
│   │   │   └── websocket/
│   │   └── infrastructure/
│   │       ├── authn/
│   │       ├── clock/
│   │       ├── eventbus/
│   │       ├── filesystem/
│   │       ├── httpserver/
│   │       ├── identity/
│   │       ├── memory/
│   │       ├── postgres/
│   │       └── recording/
│   └── terminal/
│       ├── application/
│       ├── ports/
│       └── adapters/
│           ├── audio/
│           │   ├── malgo/
│           │   ├── opus/
│           │   ├── oto/
│           │   └── processing/
│           └── transport/websocket/
├── migrations/
│   └── server/
├── pkg/
│   └── protocol/
├── contracts/
├── docs/
├── .env.example
├── docker-compose.yml
├── docker-compose.prod.yml
├── Dockerfile
├── go.mod
├── go.sum
├── bun.lock
├── package.json
├── Makefile
└── ARCHITECTURE.md
```

A árvore destaca diretórios e arquivos relevantes para a arquitetura; testes e arquivos auxiliares foram omitidos.

### 7.3 Regras de dependência

- `internal/server/domain` não importa `application`, `adapters`, bibliotecas de banco ou WebSocket.
- `internal/server/application` pode importar `domain`; contém casos de uso e as interfaces requeridas por eles.
- `internal/server/adapters/websocket` adapta mensagens e conexões às operações de aplicação.
- `internal/server/infrastructure` implementa persistência, relógio, event bus, HTTP, autenticação e armazenamento de gravações.
- `internal/terminal/application` coordena sessão, reconexão, transmissão, leases, jitter e reprodução sem depender diretamente de dispositivos concretos.
- `internal/terminal/ports` contém abstrações para áudio, codec e transporte.
- `internal/terminal/adapters` implementa essas portas com bibliotecas externas.
- `cmd/server` e `cmd/terminal` são pontos de composição e podem conhecer implementações concretas.
- `pkg/protocol` compartilha contratos de controle e áudio sem incorporar regras de negócio do domínio.
- O dashboard consome contratos HTTP; não importa pacotes internos do servidor.

---

## 8. Limites dos módulos e interfaces principais

Os exemplos desta seção são contratos conceituais. A assinatura real deve ser consultada no código-fonte antes de alterar uma interface.

### 8.1 Servidor — domínio e aplicação

Entidades principais:

- `Room`: agregado que contém atualmente ID, participantes, floor lease e estado de fechamento; sincroniza seu estado interno. A evolução adicionará nome, descrição e estado de arquivamento, sem confundir arquivamento persistente com o estado transitório de fechamento.
- `Participant`: participação identificada dentro de uma sala e associada ao `user_id` autenticado.
- `FloorLease`: concessão temporária que associa lease, participante e expiração.
- `TransmissionRecording`: registro de uma transmissão PTT, com identificação da sala, participante, lease, horários, status e `user_id` do Identity.

Casos de uso atuais incluem:

- `CreateRoom` e `CloseRoom`.
- `JoinRoom` e `LeaveRoom`.
- `RequestFloor`, `RenewFloor`, `ReleaseFloor` e `AuthorizeAudio`.
- `ListRoomRecordings`, `GetRecording` e `OpenRecordingAudio`.
- Casos de uso de organizações: criação, consulta, associação de membros, alteração de papéis/estados, remoção, transferência de propriedade, suspensão e reativação.

Evoluções de aplicação planejadas:

- `UpdateRoom` e `ArchiveRoom`, mantendo regras de domínio fora dos handlers.
- `ListMyRooms` / `ResolveAuthorizedRooms` para descobrir as salas acessíveis ao subject ou ao token.
- `CreateAccessToken`, `ListAccessTokens`, `GetAccessToken` e `RevokeAccessToken`.
- Uma política de autorização comum para operações HTTP, WebSocket, mídia e gravações.

Não introduzir uma hierarquia paralela de papéis de organização para controlar salas globais. A primeira política administrativa será global e baseada nos subjects configurados como administradores.

### 8.2 Servidor — adaptadores e infraestrutura

- `Gateway`: aceita conexão WebSocket e aplica limites de mensagem.
- `ControlHandler`: processa controle da sessão; mantém participações múltiplas por conexão e uma única sala transmissora por vez. Captura o `user_id` do contexto de autenticação.
- `AudioHandler`: valida autorização de áudio, integra gravação e encaminha pacotes.
- `AudioHub`: registra conexões por sala e encaminha aos participantes da mesma sala, exceto o remetente.
- `EventBus`: distribui eventos de domínio por sala para os assinantes daquela sala.
- `RoomHandler`: expõe endpoints HTTP de salas. Atualmente cria, lista, consulta e encerra/remove salas vazias; edição de metadados e autorização administrativa global ainda não existem.
- `RecordingHandler`: expõe endpoints HTTP autenticados para listagem, metadados e áudio de gravações; ainda precisa aplicar autorização pelo escopo da sala. Não deve filtrar gravações pelo autor (`user_id`).
- `OrganizationHandler` e `OrganizationManagementHandler`: expõem o fluxo atual de organizações e membros; devem permanecer independentes da evolução de salas.
- `Access Token Verifier`: carrega OIDC Discovery/JWKS do Fieldlink Identity e valida assinatura, issuer, audience, tipo, expiração e scope.
- `Authentication middleware`: exige `Authorization: Bearer` nas rotas `/api/*` e `/ws`, injeta `Principal` e `application.Identity` no contexto; `/health` é público.
- `RoomRepository` PostgreSQL: persiste IDs e mantém cache dos agregados carregados.
- `TransmissionRecordingRepository` PostgreSQL: persiste metadados, inclusive `user_id`.
- `RecordingService`: cria e finaliza gravações por lease, persiste metadados e coordena o stream de áudio.

Adaptadores planejados para tokens de dispositivo:

- `AccessTokenRepository`: armazena metadados e hash do token opaco, nunca o segredo original.
- `AccessTokenAuthenticator`: resolve token opaco para subject, `token_id` e conjunto autorizado de salas.
- `ActiveSessionRegistry`: relaciona `token_id` às conexões WebSocket ativas para encerrá-las durante revogação ou expiração.

### 8.3 Terminal — aplicação e portas

Responsabilidades atuais:

- `Session`: mantém a sessão de transporte e expõe controle e áudio recebidos.
- `ConnectionSupervisor`: cria sessões, acompanha o término de cada uma e repete conexões com backoff exponencial e jitter.
- `FloorLeaseKeeper`: renova automaticamente uma concessão e interrompe a renovação durante a liberação.
- `MicrophoneTransmitter`: captura frames PCM, codifica Opus e envia frames identificados por sala.
- `RoomAudioJitterBuffers`: mantém buffer de jitter por `RoomID`.
- `RoomAudioPlayback`: mantém decoder por sala, combina samples disponíveis e envia PCM à saída.
- `terminalRoomRegistry`: mantém salas desejadas, sala selecionada, lease e estado local de transmissão.
- `sessionRouter`: impede que comandos usem uma sessão antes da restauração das participações.

Evolução planejada:

- Manter a variável `LINKPTT_ACCESS_TOKEN` como configuração de credencial; depois da implementação, aceitará o token opaco `lptt_...`.
- Consultar a API de salas permitidas após a autenticação e preencher o registry de salas sem configuração manual de IDs.
- Ao reconectar, revalidar a credencial e redescobrir as salas permitidas antes de liberar comandos.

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

- O registry terminal mantém uma entrada por sala desejada.
- A sala ativa para comandos é selecionada explicitamente.
- Uma única transmissão de microfone pode estar ativa por terminal.
- A sala à qual a transmissão pertence fica registrada em `microphoneRun`.
- Sequência e timestamp de áudio são mantidos por sala.
- Os buffers de jitter são isolados por sala e limitados por configuração.
- Cada sala utiliza decoder Opus próprio.
- A saída de áudio é única e recebe a mistura dos frames disponíveis.

Quando a conexão é perdida:

- O microfone é cancelado.
- `FloorLeaseKeeper` é interrompido.
- IDs de participação e leases locais são invalidados.
- Buffers e decoders da conexão anterior são descartados.
- Frames de áudio ainda não enviados não são retransmitidos.
- Nenhuma transmissão PTT é retomada automaticamente.

A lista de salas desejadas e a sala selecionada são preservadas apenas durante a vida do processo. Não há persistência local dessas preferências entre execuções.

### 9.5 Limites de escala

O estado do event bus, AudioHub, participações, sessões e floor leases é local ao processo. A persistência PostgreSQL dos IDs das salas não transforma esse estado em distribuído.

Se duas instâncias do servidor forem executadas sem coordenação adicional, elas não compartilharão automaticamente conexões, participantes, leases ou eventos.

Escala horizontal exige decisões separadas para:

- Consistência e atomicidade do floor control.
- Roteamento de mídia entre instâncias.
- Distribuição de eventos.
- Afinidade ou roteamento das conexões.
- Expiração e recuperação após falha de nó.
- Distribuição entre instâncias das notificações de revogação de tokens.

---

## 10. API HTTP e dashboard

### 10.1 Endpoints HTTP implementados

O health check é público. As rotas `/api/*` e o handshake de `/ws` exigem um Access Token Bearer válido do Fieldlink Identity.

| Método | Endpoint | Finalidade | Resposta de sucesso |
|---|---|---|---|
| `GET` | `/health` | Health check básico do processo. | `200 OK` |
| `POST` | `/api/v1/rooms` | Criar sala com ID gerado pelo servidor; atualmente sem metadados. | `201 Created` |
| `GET` | `/api/v1/rooms` | Listar salas. Atualmente não filtra por permissões. | `200 OK` |
| `GET` | `/api/v1/rooms/{roomID}` | Consultar sala pelo ID. | `200 OK` |
| `DELETE` | `/api/v1/rooms/{roomID}` | Encerrar e remover fisicamente uma sala vazia. | `204 No Content` |
| `GET` | `/api/v1/rooms/{roomID}/recordings` | Listar gravações da sala com `limit` e `offset`. | `200 OK` |
| `GET` | `/api/v1/recordings/{recordingID}` | Consultar metadados de uma gravação. | `200 OK` |
| `GET` | `/api/v1/recordings/{recordingID}/audio` | Reproduzir ou baixar OGG/Opus; suporta HTTP Range. | `200 OK` ou `206 Partial Content` |
| `POST` | `/api/v1/organizations` | Criar organização. | `201 Created` |
| `GET` | `/api/v1/organizations` | Listar organizações do usuário autenticado. | `200 OK` |
| `GET` | `/api/v1/organizations/{organizationID}` | Consultar organização e membros. | `200 OK` |
| `POST` | `/api/v1/organizations/{organizationID}/members` | Associar usuário à organização com papel. | `201 Created` |
| `PATCH` | `/api/v1/organizations/{organizationID}/members/{userID}/role` | Alterar papel de membro. | `200 OK` |
| `PATCH` | `/api/v1/organizations/{organizationID}/members/{userID}/status` | Ativar ou suspender associação. | `200 OK` |
| `DELETE` | `/api/v1/organizations/{organizationID}/members/{userID}` | Remover associação. | `204 No Content` |
| `POST` | `/api/v1/organizations/{organizationID}/transfer-ownership` | Transferir propriedade. | `200 OK` |
| `POST` | `/api/v1/organizations/{organizationID}/suspend` | Suspender organização. | `204 No Content` |
| `POST` | `/api/v1/organizations/{organizationID}/reactivate` | Reativar organização. | `204 No Content` |
| `GET` | `/ws` | Upgrade para sessão WebSocket de controle e mídia; exige autenticação. | Handshake WebSocket |

A listagem atual de salas retorna as salas em ordem determinística por ID. Quando não há salas, retorna array vazio (`[]`), não `null`.

### 10.2 Representação atual de sala

A consulta individual e a listagem utilizam a mesma representação:

```json
{
  "id": "room-uuid",
  "status": "open",
  "participants": ["participant-id"],
  "floor": {
    "participant_id": "participant-id",
    "expires_at": "2026-12-18T12:00:30Z"
  }
}
```

O campo `floor` é omitido quando não existe uma concessão ativa. O campo `participants` representa participações atualmente conhecidas pelo agregado em memória, não um histórico persistido.

O endpoint DELETE atual rejeita sala não vazia com conflito. Após encerramento e exclusão, uma consulta posterior pelo ID retorna sala não encontrada.

### 10.3 Gravações de transmissão

A listagem por sala retorna `recordings`, `total`, `limit` e `offset`. O tamanho padrão da página é 50 itens e o máximo é 100.

Os metadados incluem ID da gravação, sala, participante, `user_id`, lease, horários, duração, amostras, tamanho do arquivo, status e motivo do encerramento.

O endpoint de áudio usa `http.ServeContent`, informa `Content-Type: audio/ogg` e suporta requisições `Range`.

**Estado de autorização:** os endpoints de gravação exigem um Access Token válido do Identity, mas ainda não verificam se o solicitante tem acesso à sala da gravação. Essa verificação por sala ainda precisa ser implementada. Uma vez autorizado na sala, o usuário poderá acessar todas as gravações dela, inclusive as realizadas por outros usuários. O `user_id` já persistido serve para identificar o autor da transmissão e para auditoria, não para restringir a reprodução. Autenticação válida sem autorização para a sala não deve revelar metadados nem áudio.

### 10.4 Erros HTTP

O handler converte erros de aplicação/domínio para respostas JSON com código estável. Entre os casos relevantes:

- `400 Bad Request`: identificador, comando ou paginação inválidos.
- `401 Unauthorized`: bearer ausente ou Access Token inválido.
- `403 Forbidden`: operação não autorizada quando a política correspondente é aplicada.
- `404 Not Found`: sala, organização ou gravação não encontrada.
- `409 Conflict`: sala não vazia ou áudio indisponível.
- `408 Request Timeout`: contexto cancelado ou deadline excedido durante a operação.
- `500 Internal Server Error`: falha não classificada como erro de entrada ou domínio.

Não expor detalhes internos, tokens ou segredos na resposta pública.

### 10.5 Evolução planejada da API de salas e tokens

Os endpoints abaixo são propostas; não estão implementados:

| Método | Endpoint proposto | Finalidade |
|---|---|---|
| `PATCH` | `/api/v1/rooms/{roomID}` | Editar nome e descrição da sala; somente administrador global. |
| `DELETE` | `/api/v1/rooms/{roomID}` | Arquivar logicamente a sala; somente administrador global. |
| `GET` | `/api/v1/me/rooms` | Retornar as salas autorizadas para a identidade ou para o token atual. |
| `POST` | `/api/v1/access-tokens` | Criar token para usuário cadastrado no Identity e uma ou mais salas; somente administrador global. |
| `GET` | `/api/v1/access-tokens` | Listar tokens e metadados sem revelar segredos; somente administrador global. |
| `GET` | `/api/v1/access-tokens/{tokenID}` | Consultar detalhes e escopo do token; somente administrador global. |
| `DELETE` | `/api/v1/access-tokens/{tokenID}` | Revogar token e encerrar sessões WebSocket associadas; somente administrador global. |

O `POST /api/v1/access-tokens` receberá, no mínimo, `name`, `user_id` (subject do Identity), `room_ids` e expiração opcional. O segredo completo será mostrado uma única vez após a criação. Uma chamada posterior nunca recuperará o segredo original.

O POST atual de criação de sala será estendido para receber `name` e `description`. O PATCH permitirá atualizar esses campos. O ID continuará sendo gerado no servidor.

A criação de token precisa associar uma conta real do Identity. Como o LinkPTT atualmente não possui diretório de usuários do Identity, a implementação deve definir como verificar/localizar o subject (por exemplo, integração administrativa suportada pelo Identity ou seleção/entrada controlada do `sub`). Não persistir silenciosamente um identificador que não possa ser validado como usuário existente.

O endpoint `/api/v1/rooms` será reservado à administração global. Usuários comuns e terminais consultarão `/api/v1/me/rooms`. Um usuário TS obterá a união das salas concedidas por tokens ativos vinculados ao seu `user_id`; um token Go verá somente as salas associadas a ele.

A listagem de tokens nunca retornará o segredo original. Deve retornar metadados como nome, usuário, salas, criação, expiração, última utilização, prefixo identificador e estado ativo/revogado.

### 10.6 Política de ciclo de vida das salas

A tabela `rooms` atual contém somente `id` e `created_at`. Uma migração futura deverá adicionar pelo menos `name`, `description` e `archived_at` (ou estado equivalente); o agregado `Room` e seus casos de uso acompanharão os campos persistentes.

Regras planejadas:

- Somente administradores globais criam, editam e arquivam salas.
- Nome é obrigatório; descrição é opcional.
- Uma sala arquivada não aparece na descoberta normal e não aceita novas participações.
- Não arquivar uma sala com participantes ou floor lease ativos.
- A ação de excluir no Dashboard será arquivamento lógico, preservando o `room_id` e as referências das gravações históricas.
- Remoção física será uma rotina separada de retenção/expurgo, depois de verificar gravações e dependências.
- Toda operação WebSocket valida que a sala está ativa e incluída no escopo do usuário ou token.
- O isolamento multi-room e a regra de um único transmissor por conexão terminal permanecem inalterados.

O estado operacional atual de `Room.Close()` não deve ser confundido com arquivamento persistente. A implementação deverá distinguir fechamento do agregado/limpeza de sessão de arquivamento da sala no catálogo.

### 10.7 Dashboard

O dashboard em `apps/dashboard` utiliza TanStack Start, React e TypeScript. Consome a API Go por cliente HTTP tipado e permanece fora do plano de mídia.

Features atuais:

- **Overview:** estado básico retornado por `/health`, contagem de salas, participações e transmissores ativos.
- **Rooms:** listagem, criação e encerramento de salas.
- **Participants:** visão das participações disponíveis por meio dos dados das salas.
- **Recordings:** listagem paginada por sala, metadados, player OGG/Opus e download.
- **Organizations:** consulta e gestão de organizações e membros, conforme as permissões `owner`/`admin` implementadas.

A rota `monitoring` ainda é placeholder. Não representa telemetria WebSocket, métricas de rede ou alertas.

Evolução planejada do Dashboard:

- Gestão global de salas com nome, descrição, edição e arquivamento.
- Gestão de tokens, exibindo nome, usuário, salas, criação, validade, última utilização e estado ativo/revogado.
- Exibição do segredo do token somente no momento da criação.
- Seleção de usuários a partir de contas já cadastradas no Fieldlink Identity, sem criar senha no LinkPTT.
- A gestão atual de organizações permanece disponível e não será migrada nem removida nesta etapa.

---

## 11. Segurança e autorização

### 11.1 Autenticação implementada com Fieldlink Identity

O LinkPTT utiliza o Fieldlink Identity como provedor OIDC. O cadastro e a senha do usuário pertencem ao Identity; o servidor LinkPTT não recebe nem armazena a senha.

Configuração atual do servidor:

- `LINKPTT_IDENTITY_ISSUER`: issuer OIDC esperado.
- `LINKPTT_IDENTITY_RESOURCE`: audience/resource destinado ao LinkPTT.
- Scope obrigatório: `linkptt:access`.

O verifier carrega o documento OIDC Discovery e o JWKS do issuer. Para aceitar um token, valida:

- Assinatura EdDSA e `kid` publicado no JWKS.
- Tipo JWT `at+jwt`.
- Issuer esperado.
- Audience/resource configurado.
- Expiração e `issued-at`.
- Subject e `client_id` obrigatórios.
- `azp`, quando presente, compatível com `client_id`.
- Presença do scope `linkptt:access`.

O middleware `RequireAuthentication` exige `Authorization: Bearer`, valida o token e injeta `Principal` e `application.Identity` no contexto. O subject validado é usado pelo `ControlHandler` como identidade da sessão WebSocket e como `UserID` das participações e gravações.

Rotas protegidas: `/api/*` e `/ws`. A rota `/health` permanece pública.

### 11.2 Limites atuais da autorização

Autenticação e autorização são conceitos separados. O estado atual já confirma a identidade, mas ainda não aplica toda a política de permissões proposta:

- As rotas de salas exigem autenticação, porém `RoomHandler` ainda não verifica se o subject é administrador global. Portanto, não assumir que somente administradores podem criar ou encerrar salas.
- `GET /api/v1/rooms` ainda não filtra o resultado por usuário ou dispositivo.
- Não existe edição de nome/descrição de salas.
- `DELETE` de sala atualmente remove fisicamente a sala vazia; a semântica de arquivamento ainda precisa ser implementada.
- As rotas de gravação exigem autenticação OIDC, mas ainda não verificam se o solicitante possui acesso à sala da gravação. A futura autorização será por sala; não haverá filtro por propriedade/autoria (`user_id`).
- O terminal Go atualmente usa um JWT emitido pelo Identity em `LINKPTT_ACCESS_TOKEN`. Não existe ainda credencial opaca `lptt_`.
- A revogação de um consentimento/token no Identity e a revogação de um futuro token de dispositivo do LinkPTT são mecanismos distintos. O token opaco deverá ter estado próprio no PostgreSQL e revogação imediata.
- O módulo de organizações aplica seus próprios papéis e regras. Ele permanece implementado e não será alterado pela administração global de salas.

Não expor gravações ou salas a usuários finais até que as verificações de autorização por usuário, token e sala estejam aplicadas nos endpoints correspondentes.

### 11.3 Administração global simplificada

A primeira versão não criará papéis `owner`/`admin`/`operator`/`viewer` para administrar salas globais. A política será:

- **Usuários comuns:** autenticam no Identity e acessam somente as salas autorizadas.
- **Administradores globais:** podem criar, editar e arquivar salas, além de criar e revogar tokens.
- **Credenciais de dispositivo:** podem ingressar, sair, solicitar/renovar/liberar PTT e enviar/receber áudio somente nas salas autorizadas.

Como mecanismo inicial simples, os subjects dos administradores poderão ser configurados em `LINKPTT_ADMIN_USER_IDS`, por exemplo como uma lista separada por vírgulas. Essa variável é uma proposta e ainda não existe na configuração atual.

A verificação de administrador deve ser centralizada em uma política/middleware reutilizável e aplicada às operações administrativas. Não confiar em flags enviadas pelo browser nem no conteúdo livre de um token de usuário.

O acesso administrativo às organizações continuará regido pelo modelo atual de organização e seus membros. Administração global de salas não concede automaticamente papéis dentro de uma organização, nem depende de uma organização.

### 11.4 Tokens opacos revogáveis para terminais Go

O token de dispositivo será um segredo aleatório e opaco, não um JWT autossuficiente. Formato visual sugerido: `lptt_` seguido de material aleatório de alta entropia.

Modelo PostgreSQL planejado:

**`access_tokens`**

| Campo | Finalidade |
|---|---|
| `id` | Identificador interno do token. |
| `user_id` | Subject do usuário cadastrado no Fieldlink Identity. |
| `name` | Nome amigável do dispositivo ou finalidade. |
| `token_hash` | Hash SHA-256 do segredo aleatório; segredo original nunca é persistido. |
| `token_prefix` | Prefixo/fingerprint não secreto para localizar o token na interface. |
| `created_by_user_id` | Subject do administrador que emitiu o token. |
| `created_at` | Data de criação. |
| `expires_at` | Expiração opcional. |
| `revoked_at` | Data da revogação; nulo enquanto ativo. |
| `last_used_at` | Última utilização registrada. |

**`access_token_rooms`**

| Campo | Finalidade |
|---|---|
| `token_id` | Referência ao token. |
| `room_id` | Sala concedida ao token. |

Restrições e comportamento:

- Gerar o segredo com fonte criptograficamente segura e entropia suficiente.
- Mostrar o segredo completo uma única vez; permitir copiar no Dashboard durante a criação.
- Armazenar apenas o hash e um prefixo/fingerprint não secreto.
- Associar cada token a um subject real do Identity e a uma ou mais salas existentes e não arquivadas.
- Permitir expiração opcional e revogação manual.
- Nunca registrar o segredo em logs, eventos ou respostas posteriores.
- Um token de dispositivo não possui permissões administrativas.
- Não armazenar senha do Identity nem reutilizar refresh token OIDC como token de dispositivo.
- A listagem posterior exibe metadados, nunca o segredo.

A sessão Go autenticada por token opaco recebe o subject do usuário, o ID interno do token e o conjunto de salas daquele token. O terminal usa o segredo no `Authorization: Bearer` e obtém suas salas por `/api/v1/me/rooms`; não precisa configurar vários `room_id` nem executar login interativo.

Para usuários TS autenticados por JWT OIDC, a política inicial será a união das salas associadas aos tokens ativos cujo `user_id` corresponda ao subject do usuário. Para o terminal Go, vale somente o escopo do token apresentado na conexão. Essa diferença mantém o usuário humano autenticado pelo Identity e limita cada dispositivo ao conjunto que recebeu.

### 11.5 Revogação e autorização durante a sessão

A validação somente no handshake não é suficiente para uma credencial revogável. O servidor deverá:

1. Validar o hash do token e seu estado (ativo, não expirado e não revogado) no início da conexão.
2. Registrar `token_id` em todas as sessões WebSocket autenticadas por credencial opaca.
3. Validar o escopo da sala em `room.join`, operações PTT e autorização de cada frame de áudio; `RoomID` informado pelo cliente nunca é prova de permissão.
4. Ao revogar um token, persistir `revoked_at` e encerrar imediatamente todas as conexões vinculadas ao `token_id`.
5. Ao encerrar a conexão, remover as participações, liberar o floor, finalizar gravações em andamento com o motivo adequado e descartar estado de sessão.
6. Encerrar sessões quando `expires_at` for alcançado, mesmo sem novas mensagens do cliente.
7. Ao reconectar, validar novamente no PostgreSQL; uma sessão antiga nunca deve ser restaurada com autorização anterior.

Na implantação de instância única, um registro em memória de `token_id` para sessões ativas pode coordenar o encerramento imediato. Se o LinkPTT evoluir para múltiplas instâncias, a revogação precisará de distribuição entre nós; não presumir que um mapa local seja suficiente em cluster.

O servidor não precisa consultar o banco para cada frame se a sessão estiver registrada e houver mecanismo confiável de revogação e expiração que encerre aquela sessão. A autorização do `room_id` e do lease continua sendo validada no caminho de mídia.

### 11.6 Autorização de salas e gravações

As seguintes regras devem ser aplicadas de forma consistente em HTTP e WebSocket:

- `room.join` verifica se a sala existe, não está arquivada e está no escopo concedido.
- `ptt.request`, `ptt.renew`, `ptt.release` e áudio dependem de uma participação válida e de uma sala autorizada.
- O servidor valida o `RoomID` do frame binário contra a sala da participação autorizada.
- `GET /api/v1/me/rooms` retorna somente salas autorizadas para a credencial atual.
- Usuário TS pode consultar e reproduzir todas as gravações das salas permitidas à sua identidade, independentemente de quem transmitiu.
- Token Go pode consultar e reproduzir todas as gravações das salas vinculadas ao token; nunca recebe acesso administrativo.
- A mesma regra de autorização por sala deve proteger listagem, consulta de metadados, reprodução e download. Não basta proteger somente a listagem.
- `user_id` persistido na gravação identifica o autor da transmissão e serve para auditoria/histórico; não deve ser usado para restringir o acesso à gravação.
- Não considerar `participant_id`, `room_id` ou `user_id` enviados livremente pelo cliente como identidade confiável.

**Política definida:** o acesso às gravações acompanha a autorização da sala. Quem pode acessar a sala pode acessar o histórico completo de gravações dela. Não existe regra de que o usuário só possa ouvir as próprias transmissões.

### 11.7 Evolução do modelo de salas

O gerenciamento de salas será global e independente das organizações.

A tabela `rooms` atual contém somente `id` e `created_at`. Uma migração futura deverá adicionar pelo menos `name`, `description` e `archived_at` (ou estado equivalente); o agregado `Room` e seus casos de uso acompanharão os campos persistentes.

Regras planejadas:

- Somente administradores globais criam, editam e arquivam salas.
- Nome é obrigatório; descrição é opcional.
- Uma sala arquivada não aparece na descoberta normal e não aceita novas participações.
- Não arquivar uma sala com participantes ou floor lease ativos.
- A ação de excluir no Dashboard será arquivamento lógico, preservando o room ID e o relacionamento com gravações históricas.
- Remoção física será uma rotina de retenção/expurgo separada, depois de verificar gravações e dependências.
- Toda operação WebSocket valida que a sala está ativa e incluída no escopo do usuário ou token.
- O isolamento multi-room e a regra de um único transmissor por conexão terminal permanecem inalterados.

### 11.8 Organizações — escopo preservado

O módulo de organizações é uma funcionalidade existente, com domínio, persistência, endpoints e políticas próprias de membros e papéis. Ele não será removido, convertido nem alterado pela implementação de tokens de dispositivo e administração global de salas.

Na arquitetura atual, organizações não são pré-requisito para criar salas, emitir tokens ou autorizar os terminais. Uma associação futura entre organizações, salas e tokens poderá ser considerada em uma etapa separada, caso surja uma necessidade concreta de produto.

---

## 12. Observabilidade e métricas

O MVP deve ser diagnosticável sem capturar áudio adicionalmente ao recurso explícito de gravação.

No estado atual há logs básicos de inicialização, falhas e eventos operacionais, além de `GET /health` e mensagens de estado/reconexão no terminal.

Uma camada padronizada de métricas Prometheus, logs estruturados, alertas e painel operacional ainda é evolução planejada.

### 12.1 Eventos úteis para logs

- Conexão aceita, encerrada ou recusada.
- Falha de autenticação e motivo classificado, sem registrar token.
- Entrada e saída de sala.
- Concessão, renovação, liberação ou expiração do floor.
- Encerramento inesperado de sessão.
- Falha de Ping/Pong e timeout de heartbeat.
- Tentativa, falha e sucesso de reconexão.
- Erro de protocolo.
- Falha de entrega e saturação de fila.
- Início, finalização e falha de gravação.
- Erro de captura, reprodução ou codec.
- Criação, expiração ou revogação de token, sem registrar o segredo.

Incluir IDs de sala, participação, lease, gravação, usuário e token quando disponíveis e apropriados. Nunca incluir tokens, segredos ou bytes de áudio.

### 12.2 Métricas candidatas

As seguintes métricas são propostas; não presumir que já estejam instrumentadas:

- `ptt_websocket_connections_active`
- `ptt_websocket_connections_total`
- `ptt_websocket_reconnect_attempts_total`
- `ptt_websocket_heartbeat_failures_total`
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
- `ptt_recordings_completed_total`
- `ptt_recordings_failed_total`
- `ptt_access_tokens_created_total`
- `ptt_access_tokens_revoked_total`
- `ptt_access_token_auth_failures_total`

Medir latência percebida em testes ponta a ponta, desde a captura até a reprodução. Não confundir tempo de processamento do servidor com latência total da rede.

`GET /health` confirma apenas que o handler HTTP respondeu; não representa readiness completo de PostgreSQL, WebSocket ou dispositivos de áudio.

### 12.3 Capacidade e metas

Não definir capacidade máxima de conexões com base apenas em estimativas.

Criar benchmarks e testes de carga variando conexões simultâneas, quantidade de salas, ouvintes por sala, taxa de mensagens por segundo, quantidade de transmissores ativos, clientes lentos, CPU, memória, filas, latência e taxa de gravações.

Uma meta de latência p95 pode ser definida após medições em LAN e redes reais. Não tratar metas experimentais como SLO validado.

---

## 13. Estratégia de testes

A arquitetura deve permitir testar regras sem microfone, alto-falante, servidor real ou banco de dados real. Adaptadores devem ter testes próprios e integração controlada.

### 13.1 Domínio e aplicação do servidor

Cobrir, no mínimo:

- Sala não concede dois floors simultâneos.
- Participante fora da sala não solicita floor.
- Participante sem lease válido não publica áudio.
- Liberação atua sobre o lease correto.
- Saída do participante libera seu floor.
- Lease expirado não autoriza novas mensagens.
- Solicitações concorrentes produzem no máximo um vencedor.
- Operações respeitam cancelamento de contexto.

### 13.2 Multi-room no servidor

Cobrir:

- Uma conexão pode entrar em várias salas.
- A mesma sala não pode ser adicionada duas vezes à sessão.
- Cada sala possui participação e inscrição de eventos independentes.
- A conexão só transmite em uma sala por vez.
- PTT concedido em uma sala não autoriza áudio de outra.
- V2 encaminha pacote somente para participantes da sala indicada e validada.
- Participante de outra sala não recebe o áudio.
- Saída de uma sala não remove a participação nas demais.
- Desconexão limpa participações e leases de todas as salas.

### 13.3 Terminal

Cobrir:

- Registry adiciona, lista, seleciona e remove salas.
- Não permite remover sala com transmissão ativa.
- Não permite transmitir em duas salas ao mesmo tempo.
- Lease é renovado e interrompido durante liberação.
- Transmissor inclui `RoomID` em cada frame V2.
- Buffers de jitter são independentes por sala.
- Decoders Opus são independentes por sala.
- Mixagem soma frames disponíveis e limita valores para `int16`.
- Encerramento do microfone fecha recursos e tenta finalizar o talkspurt.
- Sessão WebSocket envia Ping periodicamente e encerra quando Ping/Pong falha.
- `ConnectionSupervisor` repete falhas de conexão e reconecta após a sessão ativa terminar.
- Backoff cresce até o máximo, inclui jitter e reinicia após conexão estável.
- Reconexão cria uma Session diferente e não reutiliza IDs de participação ou leases anteriores.
- Registry preserva salas desejadas e a seleção ativa, mas limpa estado de PTT e buffers de áudio.
- Comandos de rede não são encaminhados durante a fase de restauração das salas.

### 13.4 Protocolo

- Round-trip de mensagens JSON de controle.
- V1 e V2 de áudio.
- `RoomID` vazio, inválido, UTF-8 inválido e acima do limite.
- Magic, versão, tipo, flags e comprimentos inválidos.
- Payload truncado ou excedendo os limites.
- Sequência, timestamp e flags de talkspurt.
- Fuzz tests dos parsers binários e JSON.

### 13.5 Repositórios e API HTTP

- Criação, leitura, listagem ordenada e exclusão em memória.
- Persistência e reconstrução dos agregados PostgreSQL.
- Reutilização dos agregados em cache.
- Listagem vazia e contexto cancelado.
- `GET /api/v1/rooms` retorna array ordenado e `[]` quando vazio.
- Criação, consulta e encerramento de sala.
- Rejeição de exclusão de sala não vazia.
- Códigos HTTP e JSON de erro.
- Criação, atualização e listagem de metadados de gravação.
- Paginação e validação de parâmetros.
- Abertura de arquivos de áudio.
- Suporte a requisições HTTP Range.
- Finalização e preservação de gravações incompletas.

### 13.6 Testes futuros de autorização e tokens

- Usuário sem Access Token não acessa `/api/*` nem `/ws`.
- Token OIDC com issuer, audience, assinatura, tipo, expiração ou scope inválido é rejeitado.
- Usuário autenticado comum não cria, edita ou arquiva salas.
- Administrador global consegue administrar salas; subject fora da lista não consegue.
- Usuário TS vê somente a união das salas concedidas pelos tokens ativos vinculados ao seu subject.
- Token Go vê somente as salas vinculadas a ele.
- Token revogado ou expirado não abre nova conexão.
- Revogar token encerra WebSocket existente e remove todas as participações associadas.
- Revogação durante uma transmissão libera floor e finaliza gravação.
- Sala fora do escopo não permite `room.join`, PTT nem áudio.
- Listagem, consulta de metadados, reprodução e download de gravações respeitam o escopo de salas autorizado; todos os registros da sala ficam acessíveis, independentemente do autor.
- O segredo é exibido somente na criação e nunca persistido em texto puro nem registrado em logs.
- Revogar um token não revoga outros tokens do mesmo usuário.
- Organizações continuam funcionando sem regressão e sem dependência da nova autorização de salas.

### 13.7 Testes ponta a ponta manuais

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

**Cenário futuro de token e revogação:**

1. Criar um usuário no Fieldlink Identity.
2. Como administrador global, criar um token para esse subject e selecionar duas salas.
3. Copiar o segredo uma única vez e configurar `LINKPTT_ACCESS_TOKEN` no terminal Go.
4. Iniciar o terminal e confirmar que ele descobre/entra somente nas duas salas autorizadas.
5. Tentar ingressar em uma terceira sala não autorizada e confirmar a rejeição.
6. Iniciar uma transmissão PTT e revogar o token pelo Dashboard.
7. Confirmar encerramento da conexão, liberação do floor, finalização da gravação e impossibilidade de reconexão usando o token revogado.

**Cenário de gravação e resiliência atual:**

1. Solicitar PTT e transmitir áudio; confirmar metadados e arquivo OGG/Opus.
2. Liberar PTT e validar status `completed` e reprodução pelo endpoint HTTP/dashboard.
3. Repetir com lease sem áudio e validar `no_audio`.
4. Interromper a rede de um terminal conectado; confirmar detecção, backoff e permanência da CLI.
5. Restabelecer a rede; confirmar nova Session, novos `participant_id` e restauração das salas desejadas.
6. Confirmar que PTT e microfone não são retomados e que um novo lease precisa ser solicitado.
7. Confirmar que uma gravação ativa é finalizada quando sua participação se desconecta.

### 13.8 Qualidade no desenvolvimento e CI

Comandos Go utilizados no projeto:

```bash
gofmt -w <arquivos.go>
go test ./...
go test -race ./...
go vet ./...
make build
```

Comandos do dashboard devem incluir typecheck e build Bun conforme os scripts definidos em `apps/dashboard/package.json`.

---

## 14. Estado e plano de implementação

As fases abaixo distinguem o que existe no código do que está planejado. Uma fase parcialmente concluída não deve ser descrita como finalizada por completo.

### Fase 1 — Fundação do monorepo

**Estado: base implementada.** Módulo Go na raiz, estrutura de servidor e terminal, Makefile, Bun e comandos de build/testes.

### Fase 2 — Domínio e floor control

**Estado: implementada no fluxo atual.** Entidades de sala, participante e floor lease; casos de uso de entrada, saída, solicitação, renovação, liberação e autorização; testes de domínio, aplicação, concorrência e expiração.

### Fase 3 — Protocolo e servidor WebSocket

**Estado: implementada.** Controle JSON, áudio V1/V2, gateway, sessões multi-room, validação de lease, fan-out por sala e limites de filas/conexões.

### Fase 4 — Codec e áudio no terminal

**Estado: implementada e validada manualmente.** Captura PCM com `malgo`, Opus com `gopus`, saída com `oto`, transmissão, reprodução, buffers de jitter e mixagem por sala.

**Pendência:** validar mais sistemas operacionais, dispositivos e hardware Raspberry Pi.

### Fase 5 — Persistência e API de salas

**Estado: implementação básica concluída.** Repositório PostgreSQL para IDs de sala; criar, listar, consultar e encerrar sala.

**Pendências:** metadados editáveis, autorização administrativa global, descoberta por usuário/token e arquivamento lógico.

### Fase 6 — Dashboard administrativo

**Estado: MVP implementado.** Overview, salas, participantes, gravações, player/download e gestão de organizações/membros.

**Pendências:** CRUD completo de metadados de salas, gestão de tokens e monitoramento com telemetria real.

### Fase 7 — Gravação de transmissões

**Estado: implementada.** Metadados no PostgreSQL, arquivos OGG/Opus no filesystem, reconstrução de DTX, finalização do ciclo de vida, API de gravações e integração no Dashboard. O `user_id` do Identity já é persistido.

**Pendência de segurança:** aplicar autorização pelo escopo de sala nos endpoints de gravação. O histórico completo da sala deve ficar visível a todos os usuários autorizados naquela sala; `user_id` permanece apenas como identificação do autor.

### Fase 8 — Heartbeat e reconexão do terminal

**Estado: implementada.** Ping/Pong, supervisor com backoff e jitter, restauração das salas desejadas, novos `participant_id` após reconexão e limpeza de leases, microfone e buffers antigos.

### Fase 9 — Autenticação OIDC e organizações

**Estado: implementação base concluída.** Verificador de Access Token do Fieldlink Identity, middleware protegendo `/api/*` e `/ws`, subject propagado para aplicação/sessão/gravação e gestão de organizações/membros.

**Pendências:** autorização global de salas e autorização das gravações pelo escopo de sala. O modelo de organizações permanece como funcionalidade existente e possível ponto de evolução futura.

### Fase 10 — Administração global de salas

**Estado: planejada.**

- Definir os subjects administradores por `LINKPTT_ADMIN_USER_IDS`.
- Centralizar a política de administrador global.
- Adicionar `name`, `description` e arquivamento persistente ao agregado/tabela `rooms`.
- Implementar atualização de sala e arquivamento lógico.
- Bloquear criação/edição/arquivamento para usuários comuns.
- Criar `GET /api/v1/me/rooms` para devolver somente as salas permitidas.
- Preservar gravações e referências históricas quando uma sala for arquivada.

### Fase 11 — Tokens de dispositivo revogáveis

**Estado: planejada.**

- Criar migrations e repositórios `access_tokens` e `access_token_rooms`.
- Criar, listar, consultar e revogar tokens pela API/Dashboard.
- Vincular token a `user_id` do Identity e uma ou mais salas.
- Definir como localizar/validar que o subject informado corresponde a usuário existente no Identity.
- Armazenar hash, nunca o segredo original; exibir o token uma única vez.
- Autenticar JWT OIDC para usuários TS e token opaco para terminais Go.
- Adaptar `/ws` e `/api/v1/me/rooms` para reconhecer ambos os tipos de credencial.
- Vincular `token_id` às sessões ativas e encerrar conexões na revogação/expiração.
- Fazer o terminal Go descobrir e ingressar nas salas do token sem configuração manual de room IDs.
- Testar a revogação com conexão WebSocket e transmissão PTT ativas.

### Fase 12 — Autorização de gravações

**Estado: planejada.**

- Filtrar listagem, metadados e áudio pelas salas autorizadas.
- Aplicar autorização de listagem, metadados, reprodução e download com base no escopo de salas autorizado.
- Permitir que qualquer usuário autorizado em uma sala acesse todas as gravações da sala, independentemente do autor.
- Manter `user_id` exclusivamente como atribuição da transmissão e dado de auditoria, não como filtro de acesso.
- Assegurar que o token Go só consulte gravações das salas associadas ao token.
- Testar que autenticação válida sem permissão não revela gravações.

### Fase 13 — Observabilidade e endurecimento

**Estado: parcial / planejada.**

- Padronizar logs e motivos de encerramento.
- Adicionar métricas e benchmarks.
- Testar carga, clientes lentos, desconexões e concorrência.
- Medir latência ponta a ponta e consumo de recursos.
- Validar build no Raspberry Pi.
- Implementar monitoramento operacional no Dashboard.
- Definir retenção/expurgo de gravações, backup e recuperação.

---

## 15. Regras para futuras contribuições e LLMs

Esta seção deve ser lida antes de implementar novas funcionalidades ou alterar arquitetura.

### 15.1 Regras obrigatórias

1. Preservar os limites de dependência. Domínio não importa bibliotecas de infraestrutura.
2. Não colocar regra de negócio em handlers. Handlers adaptam protocolos para casos de uso.
3. Não transmitir PCM pela rede. O plano de mídia transporta pacotes Opus.
4. Não usar JSON/Base64 para áudio. Áudio é mensagem WebSocket binária.
5. Não decodificar ou transcodificar no servidor no fluxo normal de distribuição. A gravação possui pipeline separado.
6. Não confiar no cliente para decidir quem fala. O servidor valida participação, sala e floor lease.
7. Manter exclusividade de transmissão por conexão terminal. Um terminal pode participar de várias salas, mas transmite em uma só por vez.
8. Isolar estado de mídia por sala. Buffers, decoders, sequência, timestamp e encaminhamento não devem vazar entre salas.
9. Não compartilhar instâncias mutáveis de encoder/decoder entre streams ou goroutines.
10. Não fazer I/O de rede no callback do dispositivo de áudio. Usar filas limitadas e processamento assíncrono.
11. Não criar filas ilimitadas. Toda fila de áudio deve ter capacidade e política de saturação definidas.
12. Distinguir persistência de sala de estado de sessão. IDs, metadados de gravações e organizações persistem; participantes e leases atualmente não.
13. Não introduzir Redis, NATS ou cluster sem requisito comprovado. Primeiro medir os limites da instância única.
14. Não acoplar dashboard ao WebSocket de áudio. Dashboard usa API HTTP.
15. Não adicionar interfaces genéricas sem motivo concreto. Portas devem refletir necessidades reais.
16. Manter contratos versionados. Alterações incompatíveis exigem versão nova ou migração explícita.
17. Adicionar testes ao alterar domínio, protocolo, persistência ou concorrência.
18. Atualizar fakes e mocks quando uma interface mudar.
19. Medir antes de otimizar ou afirmar capacidade de conexões.
20. Documentar o estado real. Marcar explicitamente o que está implementado, parcial ou planejado.
21. Reconectar sem restaurar autorização. Uma nova sessão recebe novos IDs de participação; nenhum floor lease ou estado de transmissão é válido após a perda da conexão.
22. Não retransmitir frames antigos. Frames produzidos para uma sessão interrompida são descartados.
23. Preservar a separação de gravação. O servidor grava somente frames autorizados, mantém metadados no PostgreSQL e artefatos no storage configurado.
24. Proteger gravações com autenticação e autorização pelo escopo da sala; qualquer usuário autorizado na sala pode acessar todas as gravações dela. O `user_id` da gravação identifica o autor, mas não restringe o acesso.
25. Fieldlink Identity é a fonte de identidade humana. LinkPTT nunca armazena senha de usuário.
26. O JWT OIDC identifica usuários; o futuro token opaco identifica um dispositivo/credencial e seu escopo de salas. Não confundir os dois tipos.
27. Token opaco deve ter entropia alta, segredo exibido uma única vez e hash persistido; nunca registrar o segredo.
28. Aplicar escopo em `room.join`, operações de PTT, autorização de áudio e consultas de gravações. Nunca confiar no `room_id` enviado pelo cliente.
29. Revogar um token deve encerrar as sessões WebSocket associadas, liberar leases e finalizar gravações em andamento.
30. Tokens de dispositivo nunca concedem privilégios administrativos.
31. Administração global de salas é independente das organizações. Não remover ou alterar o módulo de organizações sem uma decisão arquitetural futura específica.
32. Exclusão de sala no Dashboard deve preservar gravações e referências históricas; preferir arquivamento lógico à remoção física.
33. Não declarar tokens opacos, autorização por escopo ou edição de salas como implementados até que código, migrações e testes existam.
34. A autorização de uma gravação deriva da sala à qual ela pertence. Uma vez comprovado o acesso à sala, o histórico integral dessa sala fica disponível, independentemente de quem realizou cada transmissão.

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
7. Se a operação for protegida por token, validar o escopo no servidor antes de executar o caso de uso.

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
5. Distribuir eventos de revogação de tokens para todas as instâncias.
6. Testar expiração de lease, falha de nó, reconexão e duplicidade de eventos.
7. Documentar garantias de consistência e modos de falha.

### 15.6 Formato de uma decisão arquitetural

Decisões que alterem protocolos, limites de módulos, persistência, segurança ou topologia devem ser registradas em `docs/architecture/ADR-NNN-titulo.md`, contendo:

- Contexto e problema.
- Requisitos e restrições.
- Opções consideradas.
- Decisão escolhida.
- Consequências positivas e negativas.
- Plano de migração, quando houver.

Não reescrever o documento para esconder decisões antigas: registrar a mudança e atualizar o status das decisões afetadas.

---

## 16. Referências técnicas

- [RFC 6716 — Definition of the Opus Audio Codec](https://www.rfc-editor.org/rfc/rfc6716.html)
- [RFC 7587 — RTP Payload Format for the Opus Speech and Audio Codec](https://www.rfc-editor.org/rfc/rfc7587.html)
- [RFC 9068 — JSON Web Token (JWT) Profile for OAuth 2.0 Access Tokens](https://www.rfc-editor.org/rfc/rfc9068.html)
- [coder/websocket — Go WebSocket library](https://github.com/coder/websocket)
- [gopus — Go Opus codec](https://github.com/thesyncim/gopus)
- [malgo — Go bindings for miniaudio](https://github.com/gen2brain/malgo)
- [oto — Go audio output](https://github.com/ebitengine/oto)
- [pgx — PostgreSQL driver and toolkit for Go](https://github.com/jackc/pgx)
- [TanStack Start — Documentation](https://tanstack.com/start/latest/docs/framework/react/overview)
- [Bun — Documentation](https://bun.sh/docs)

---

## 17. Resumo executivo

O LinkPTT possui um fluxo funcional de comunicação PTT entre servidor Go e terminais Go. O terminal participa de várias salas pela mesma conexão WebSocket, seleciona uma sala para transmitir e recebe áudio das salas em que participa. Cada sala mantém estado de participação, floor e roteamento isolados; cada terminal transmite em somente uma sala por vez.

O servidor valida participação, sala e floor lease antes do encaminhamento do áudio. O envelope V2 inclui `RoomID` e permite ao servidor validar e rotear o pacote para os participantes corretos. O terminal mantém buffers de jitter e decoders independentes por sala e combina os frames recebidos em uma única saída de áudio.

O PostgreSQL persiste IDs de salas, metadados de gravações com `user_id` do Identity e dados de organizações/membros. Arquivos OGG/Opus são armazenados no filesystem. Participantes, conexões, leases, inscrições e fan-out permanecem em memória e são recriados após reinicialização.

O Fieldlink Identity é a fonte de identidade. O servidor já valida Access Tokens OIDC/JWT e exige autenticação nas rotas `/api/*` e no WebSocket `/ws`; `/health` permanece público. O subject validado é propagado à sessão e aos metadados das gravações. A gestão de organizações e membros também está implementada e permanece inalterada.

O dashboard possui overview, gerenciamento básico de salas, participantes, gravações e organizações. O terminal Go atualmente usa um JWT do Identity configurado em `LINKPTT_ACCESS_TOKEN`.

A próxima evolução aprovada simplifica a autorização operacional sem remover organizações: administração global de salas, usuários humanos autenticados pelo Identity e tokens opacos revogáveis para dispositivos Go. Um token de dispositivo será associado a um usuário e a uma ou mais salas, e servirá como configuração de acesso do terminal Go. O terminal descobrirá suas salas autorizadas e continuará usando o modelo multi-room existente.

Tokens opacos não serão JWTs autossuficientes. O servidor armazenará somente o hash do segredo, verificará expiração/revogação e encerrará sessões WebSocket ativas quando o token for revogado. Cada operação de sala, PTT, áudio e gravação deverá respeitar o escopo correspondente. Tokens de dispositivo nunca terão poderes administrativos.

A exclusão de salas deverá evoluir para arquivamento lógico, preservando IDs e gravações históricas. A autorização de gravações deverá considerar as salas permitidas: quem tem acesso a uma sala poderá acessar todo o histórico dela. O `user_id` apenas identifica quem transmitiu. As organizações continuam como funcionalidade atual, independente, e poderão futuramente ser relacionadas às salas caso exista necessidade real.

A regra arquitetural central permanece: **o domínio conhece salas, participantes, leases e estados de gravação; a aplicação orquestra casos de uso; os adaptadores conhecem hardware, codec, rede, HTTP, identidade e banco de dados.**

O servidor controla autorização, gravação e roteamento; o terminal controla captura, codificação, decodificação, reprodução e resiliência da conexão; o dashboard administra por HTTP e não participa do plano de mídia. A documentação deve continuar separando capacidades implementadas de decisões planejadas.
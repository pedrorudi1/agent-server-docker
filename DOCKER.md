# Rodando no Coolify (imagem Docker — fork não oficial)

Este repositório é um **fork não oficial** do [T3 Code](https://github.com/pingdotgg/t3code)
(MIT). Ele adiciona um `Dockerfile` e um `docker-compose.yml` para rodar o servidor
headless do T3 Code (`t3 serve`) no [Coolify](https://coolify.io), com domínio e HTTPS
gerenciados pelo proxy do Coolify (Traefik ou Caddy).

A imagem **não modifica o T3 Code**: ela baixa o release oficial (`v<versão>`), confere o
SHA-256 e executa `t3 serve` em loopback (`127.0.0.1:3774`) atrás de um gate de senha
(`authproxy`) exposto na porta `3773`. Nome, marca e código do T3 Code pertencem ao
T3 Tools, Inc. — veja [TRADEMARK.md](./TRADEMARK.md).

## Por que Debian e não Alpine

Os builds Linux oficiais do T3 Code são binários **glibc** (`linux-x64` / `linux-arm64`) e
não rodam em musl/Alpine. Por isso a imagem usa `debian:trixie-slim` por dentro — o host
Alpine do Coolify não é problema, cada container tem o próprio userland.

## Senha de acesso (obrigatória)

O acesso é protegido por **senha** em duas camadas:

1. **Gate de senha dentro do container (`authproxy`)**: quem abrir a URL é levado para uma
   página de login simples (`/_gate/login`) e digita a senha da variável de ambiente
   **`ADMIN_PASSWORD`**, definida somente no Coolify (nunca no repositório). Com a senha
   certa, o gate cria um cookie `HttpOnly` (validade de 30 dias, `SameSite=Lax` e `Secure`
   quando o acesso é HTTPS) assinado com HMAC derivado da senha — o SPA, as chamadas de
   API e o WebSocket do T3 Code autenticam pelo próprio cookie, sem novo prompt. Sem
   `ADMIN_PASSWORD` o container **recusa iniciar** (fail closed). O gate escuta em `:3773`
   e repassa HTTP e WebSocket para o T3 Code em `127.0.0.1:3774`.
   Para scripts/`curl`, o HTTP Basic Auth com a mesma senha (usuário livre) continua
   aceito; respostas 401 não enviam `WWW-Authenticate`, então o navegador não abre prompt
   de Basic Auth a cada requisição.
2. **Pareamento do T3 Code**: mesmo depois da senha, o navegador ainda precisa do link de
   pareamento de uso único (`t3-pair-link`) para ganhar sessão. Ter a URL não dá acesso a
   nada.

Por que o gate não fica no proxy do Coolify: labels de Compose com `${VAR}` **não são
interpolados** pelo Coolify (ele escapa `$` antes de gerar o compose implantável), e o
Traefik exige hash bcrypt no Basic Auth. A tentativa de label `traefik.http.middlewares`
com `${BASIC_AUTH_USERS}` fazia o Traefik falhar (`error parsing BasicUser: ${...}`) e
derrubava o router — resultado: **503** na página do Coolify. O gate interno funciona com
qualquer proxy e não depende de labels.

Basic Auth puro também não basta para apps com WebSocket: o navegador não reenvia o
cabeçalho `Authorization` no handshake do `/ws`, o que gerava 401 e um novo prompt de senha
a cada reconexão. Com o login por cookie isso não acontece.

Para trocar a senha: altere `ADMIN_PASSWORD` no Coolify e faça redeploy. Para revogar
todos os pareamentos: `t3 auth pairing list` / `t3 auth pairing revoke` no terminal do
container.

> **Apps nativos (iOS/Android):** eles falam direto com a API do T3 e não passam pela
> página de login/cookie, então ficam bloqueados pelo gate. Use o navegador do celular
> (funciona bem, inclusive WebSocket).

## O que a imagem faz

- `t3 serve` em `127.0.0.1:3774` como usuário não-root `t3` (uid/gid 1000), com `tini` como
  PID 1. O T3 Code não fica exposto diretamente: só o gate em `:3773` escuta em todas as
  interfaces.
- `authproxy`: binário estático em Go (stdlib) que serve a página de login, valida
  `ADMIN_PASSWORD` em tempo constante e mantém o cookie de sessão; também aceita Basic
  Auth (para `curl`) e faz proxy reverso de tudo, incluindo upgrade de WebSocket, para o
  T3. Rotas internas: `/_gate/login` e `/_gate/logout`.
- `bin/start`: sobe `t3 serve` e `authproxy` juntos; se qualquer um cair, o container para
  e o Docker/Coolify reinicia.
- Volume `/data` (é o `HOME` do usuário): banco SQLite do T3 Code, logins dos agentes,
  projetos (`/data/projects`) e ferramentas instaladas pelo usuário.
- **Claude Code (harness)**: não vem na imagem (a licença da Anthropic não permite
  redistribuí-lo). No primeiro start o entrypoint baixa e instala o Claude Code pelo
  instalador oficial da Anthropic em `/data/.local/bin/claude` (fica no volume e é
  reutilizado nos restarts). O log fica em `/data/claude-install.log`. O botão **Set up**
  do próprio T3 Code (Settings → Providers → Claude Code) também instala, se precisar.
- `t3-pair-link`: gera o link de pareamento (`https://seu-dominio/pair#token=...`) para o
  navegador/celular.
- Healthcheck em `http://127.0.0.1:3774/` (direto no T3, sem senha).

## Deploy no Coolify

Pré-requisitos: um registro DNS (ex.: `t3.seudominio.com`) apontando para o servidor do
Coolify, com portas 80/443 abertas no proxy.

1. No Coolify: **+ New Resource → Public Repository**, use
   `https://github.com/pedrorudi1/agent-server-docker`.
2. **Build Pack**: `Docker Compose`. **Base Directory**: `/`. **Docker Compose Location**:
   `/docker-compose.yml`. Clique em **Deploy** (o build baixa ~200 MB do release oficial e
   compila o gate Go; o `.dockerignore` evita enviar o monorepo inteiro como contexto).
3. Abra o recurso (Service) → **Environment Variables** e defina:
   - `ADMIN_PASSWORD=uma-senha-longa-e-unica` (**obrigatória**; é a senha do prompt do
     navegador)
   - `PUBLIC_URL=https://t3.seudominio.com` (usada pelo `t3-pair-link`)
   O volume `/data` já está declarado no compose (`t3-data`); mantenha o volume criado
   pelo Coolify. Não existe mais hash nem `BASIC_AUTH_USERS`.
4. Em **Domains → Add domain**: `https://t3.seudominio.com`, **Service** `t3` (ou o nome do
   serviço no compose), **Port** `3773`. Redeploy. O proxy do Coolify cuida do TLS e do
   WebSocket; o gate de senha cuida da autenticação.
5. **Pareamento**: abra o terminal do container no Coolify (ou via SSH:
   `docker exec -it <container> t3-pair-link`) e rode:

   ```bash
   t3-pair-link
   ```

   Ele imprime `Pair URL: https://t3.seudominio.com/pair#token=...` (TTL padrão 15 min,
   ajustável com `T3_PAIR_TTL=30m`). Abra o link **uma vez** no navegador do computador ou
   celular, entre com a senha (`ADMIN_PASSWORD`) na página de login e o dispositivo fica
   autorizado.
   Tokens podem ser revogados/listados com `t3 auth pairing list` /
   `t3 auth pairing revoke`.
6. **Login do Claude**: entre na interface, abra **Settings → Providers → Claude Code** e
   clique em **Set up**. O T3 Code conduz o login em `claude.ai` no navegador e mostra um
   código para colar na interface — escolha **Claude subscription** (assinatura, não API
   key). Alternativa no terminal do container: `docker exec -it -u t3 <container> claude`
   e `/login`.
7. **Projetos**: crie o projeto apontando para uma pasta em `/data/projects` (ou clone um
   repositório por lá). Para commits, defina a identidade do git uma vez:
   `git config --global user.name "..."` e `git config --global user.email "..."` (fica em
   `/data/.gitconfig`).

## Variáveis de ambiente

| Variável | Padrão | Descrição |
|---|---|---|
| `ADMIN_PASSWORD` | — | **Obrigatória.** Senha da página de login do gate (cookie de 30 dias; Basic Auth também aceito para scripts). Defina no Coolify; sem ela o container não inicia. |
| `PUBLIC_PORT` | `3773` | Porta pública do gate (é a porta que o proxy do Coolify deve usar) |
| `T3CODE_PORT` | `3774` | Porta interna do T3 Code (loopback; não mude sem motivo) |
| `T3CODE_HOST` | `127.0.0.1` | Interface de bind do T3 Code (loopback por padrão) |
| `T3CODE_HOME` | `/data` | Diretório de dados (o mesmo do volume) |
| `T3CODE_NO_BROWSER` | `1` | Não abre navegador (headless) |
| `PUBLIC_URL` | — | URL pública HTTPS usada pelo `t3-pair-link` |
| `T3CODE_TELEMETRY_ENABLED` | padrão do T3 | `false` desliga a telemetria de produto |
| `T3_PAIR_TTL` | `15m` | Validade do link gerado pelo `t3-pair-link` |

## Solução de problemas

- **503 "This site is not available" (página do Coolify)**: o proxy do Coolify não
  conseguiu falar com o container. Verifique, nesta ordem: (1) **Domains** apontando para
  o Service `t3`, **Port** `3773`; (2) "Connect To Predefined Network" ligado no serviço,
  se existir a opção; (3) logs do container: o healthcheck deve responder `200` em
  `127.0.0.1:3774`; (4) **Servers → Proxy → Logs** — erros de `BasicUser`/middleware
  indicam que sobrou algum label de auth no compose/deployable compose, remova.
- **O navegador pede senha toda hora**: isso era o Basic Auth (o WebSocket não reenvia o
  header `Authorization`). A versão atual usa login em `/_gate/login` + cookie de 30
  dias; se ainda acontecer, o deploy não puxou a imagem nova — faça **Force rebuild**.
  Se o login não "grudar", verifique se o navegador aceita cookies para o domínio.
- **Container não inicia / log `[entrypoint] ADMIN_PASSWORD nao definido`**: defina
  `ADMIN_PASSWORD` em **Environment Variables** do serviço e faça redeploy.
- **WebSocket não conecta (tela presa em carregando)**: o proxy precisa repassar upgrade
  (Traefik/Caddy padrão do Coolify fazem isso). O gate interno repassa `Upgrade` sem
  alterar cabeçalhos; no navegador o `/ws` usa o cookie de login, e em `curl` use
  `-b t3_gate=...` ou `-u admin:senha`.

## Atualizar a versão do T3 Code

Altere `T3_VERSION` em `docker-compose.yml` (e o `ARG T3_VERSION` do `Dockerfile`) para a nova
tag de release e faça redeploy no Coolify. Evite rodar `t3 update` dentro do container: a
imagem é pinada por design.

## Backup e migração

Tudo que importa está em `/data`: banco do T3 Code, logins dos agentes (`.claude`, `.codex`,
etc.), projetos e ferramentas. Faça backup do conteúdo do volume `t3-data` (ou copie
`/data` com o container parado). Para migrar, use o mesmo volume em outro servidor.

## Segurança e observações

- O acesso tem senha (gate no container) + pareamento por token de uso único do T3. Não é
  possível usar só a URL para entrar.
- `ADMIN_PASSWORD` fica apenas nas variáveis do Coolify (armazenadas no banco dele), nunca
  no repositório público. Use uma senha longa. A senha trafega só no POST do login dentro
  do HTTPS do proxy; o cookie de sessão é `HttpOnly`, `SameSite=Lax` e `Secure` em HTTPS, e
  um HMAC derivado da senha (trocar a senha invalida todas as sessões). O tráfego entre o
  proxy e o container é interno; o T3 escuta apenas em loopback.
- Apps nativos do T3 não passam pelo login por cookie — use o navegador do celular. Não
  existe como desligar o gate sem alterar a imagem: sem `ADMIN_PASSWORD` o container não
  inicia.
- Os agentes rodam com privilégios do usuário `t3` dentro do container: não monte
  `docker.sock` nem credenciais desnecessárias; o isolamento é o container.
- **Não redistribua** o Claude Code embutido na imagem; a instalação é feita em runtime.
- Arquiteturas: `amd64` (`linux-x64`, testada) e `arm64` (`linux-arm64`, prevista no
  Dockerfile).
- Este repositório é um fork de empacotamento, não oficial. O T3 Code oficial não publica
  imagem Docker para servidor; as imagens oficiais são instaladores para desktop/CLI.

## Testado localmente

- Download do release `v0.1.17` e verificação do `SHA256SUMS`.
- `t3 serve` com `T3CODE_HOST=127.0.0.1`/`T3CODE_PORT=3774` via symlink (como no
  container): SPA e assets respondendo HTTP 200.
- `authproxy` (compilado com Go 1.27.5 para amd64 e arm64) entre T3 real e cliente:
  navegador em `/` recebe `302` para `/_gate/login`; API/WS sem sessão recebem `401` sem
  `WWW-Authenticate`; login com senha errada `401`; login correto `303` com cookie
  `HttpOnly`/`SameSite=Lax` (`Secure` com `X-Forwarded-Proto: https`); SPA e assets `200`
  com cookie; Basic Auth via `curl` `200`; WebSocket `101` com cookie (e `401` sem);
  `next=//evil.com` neutralizado; logout limpa o cookie; falha imediata (`exit 1`) sem
  `ADMIN_PASSWORD`.
- `t3 auth pairing create --base-url https://...`: link `/pair#token=...` gerado.
- `t3 serve` com `T3CODE_HOME` no volume: cria `userdata/`, `worktrees/`, `caches/`.
- O build da imagem em si não foi executado no ambiente de desenvolvimento (sem Docker);
  o primeiro deploy no Coolify é a validação final do `docker build`.

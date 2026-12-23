# Rodando no Coolify (imagem Docker — fork não oficial)

Este repositório é um **fork não oficial** do [T3 Code](https://github.com/pingdotgg/t3code)
(MIT). Ele adiciona um `Dockerfile` e um `docker-compose.yml` para rodar o servidor
headless do T3 Code (`t3 serve`) no [Coolify](https://coolify.io), com domínio e HTTPS
gerenciados pelo proxy do Coolify.

A imagem **não modifica o T3 Code**: ela baixa o release oficial (`v<versão>`), confere o
SHA-256 e executa `t3 serve` na porta `3773`. Nome, marca e código do T3 Code pertencem ao
T3 Tools, Inc. — veja [TRADEMARK.md](./TRADEMARK.md).

## Por que Debian e não Alpine

Os builds Linux oficiais do T3 Code são binários **glibc** (`linux-x64` / `linux-arm64`) e
não rodam em musl/Alpine. Por isso a imagem usa `debian:trixie-slim` por dentro — o host
Alpine do Coolify não é problema, cada container tem o próprio userland.

## Senha de acesso (obrigatória)

O acesso ao domínio é protegido por **senha** em duas camadas:

1. **HTTP Basic Auth no proxy do Coolify (Traefik)**: quem abrir a URL precisa de
   usuário/senha antes de ver qualquer coisa do T3 Code. É isso que impede que alguém
   com apenas o link acesse o servidor. Configurado pelos labels
   `traefik.http.middlewares.agent-auth.basicauth.users` +
   `coolify.traefik.middlewares=agent-auth` no `docker-compose.yml`, lendo a variável
   `BASIC_AUTH_USERS` (definida só no Coolify, nunca no repositório).
2. **Pareamento do T3 Code**: mesmo depois do Basic Auth, o navegador ainda precisa do
   link de pareamento de uso único (`t3-pair-link`) para ganhar sessão. Ou seja, ter a
   URL não dá acesso a nada.

Gere o hash bcrypt da senha (o `$` do hash vai como está):

```bash
docker run --rm httpd:2.4-alpine htpasswd -nbB admin 'uma-senha-forte'
# saída: admin:$2y$05$....  -> cole o valor inteiro em BASIC_AUTH_USERS
```

Para trocar a senha: gere outro hash, atualize `BASIC_AUTH_USERS` no Coolify e faça
redeploy. Para revogar todos os pareamentos: `t3 auth pairing list` / `revoke`.

> **Apps nativos (iOS/Android):** eles não enviam HTTP Basic Auth, então com essa camada
> ligada o acesso pelo app nativo é bloqueado. Use o navegador do celular (funciona bem).
> Se precisar do app nativo, desative o Basic Auth e conte só com o pareamento — mas aí
> a proteção passa a ser só o token de pareamento.

## O que a imagem faz

- `t3 serve` em `0.0.0.0:3773` como usuário não-root `t3` (uid/gid 1000), com `tini` como PID 1.
- Volume `/data` (é o `HOME` do usuário): banco SQLite do T3 Code, logins dos agentes,
  projetos (`/data/projects`) e ferramentas instaladas pelo usuário.
- **Claude Code (harness)**: não vem na imagem (a licença da Anthropic não permite
  redistribuí-lo). No primeiro start o entrypoint baixa e instala o Claude Code pelo
  instalador oficial da Anthropic em `/data/.local/bin/claude` (fica no volume e é
  reutilizado nos restarts). O log fica em `/data/claude-install.log`. O botão **Set up**
  do próprio T3 Code (Settings → Providers → Claude Code) também instala, se precisar.
- `t3-pair-link`: gera o link de pareamento (`https://seu-dominio/pair#token=...`) para o
  navegador/celular.
- Healthcheck em `http://127.0.0.1:3773/`.

## Deploy no Coolify

Pré-requisitos: um registro DNS (ex.: `t3.seudominio.com`) apontando para o servidor do
Coolify, com portas 80/443 abertas no proxy.

1. No Coolify: **+ New Resource → Public Repository**, use
   `https://github.com/pedrorudi1/agent-server-docker`.
2. **Build Pack**: `Docker Compose`. **Base Directory**: `/`. **Docker Compose Location**:
   `/docker-compose.yml`. Clique em **Deploy** (o build baixa ~200 MB do release oficial;
   o `.dockerignore` evita enviar o monorepo inteiro como contexto).
3. Abra o recurso (Service) → **Environment Variables** e defina:
   - `PUBLIC_URL=https://t3.seudominio.com`
   - `BASIC_AUTH_USERS=admin:$2y$05$...` (saída do `htpasswd -nbB`, veja acima) — sem
     isso o label de Basic Auth fica inválido e o acesso não é protegido.
   O volume `/data` já está declarado no compose (`t3-data`); mantenha o volume criado
   pelo Coolify.
4. Em **Domains → Add domain**: `https://t3.seudominio.com`, **Service** `t3` (ou o nome do
   serviço no compose), **Port** `3773`. Redeploy. O proxy do Coolify cuida do TLS e do
   WebSocket.
5. **Pareamento**: abra o terminal do container no Coolify (ou via SSH:
   `docker exec -it <container> t3-pair-link`) e rode:

   ```bash
   t3-pair-link
   ```

   Ele imprime `Pair URL: https://t3.seudominio.com/pair#token=...` (TTL padrão 15 min,
   ajustável com `T3_PAIR_TTL=30m`). Abra o link **uma vez** no navegador do computador ou
   celular para autorizar o dispositivo. Tokens podem ser revogados/listados com
   `t3 auth pairing list` / `t3 auth pairing revoke`.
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
| `T3CODE_PORT` | `3773` | Porta HTTP/WebSocket do servidor |
| `T3CODE_HOST` | `0.0.0.0` | Interface de bind |
| `T3CODE_HOME` | `/data` | Diretório de dados (o mesmo do volume) |
| `T3CODE_NO_BROWSER` | `1` | Não abre navegador (headless) |
| `PUBLIC_URL` | — | URL pública HTTPS usada pelo `t3-pair-link` |
| `T3CODE_TELEMETRY_ENABLED` | padrão do T3 | `false` desliga a telemetria de produto |
| `T3_PAIR_TTL` | `15m` | Validade do link gerado pelo `t3-pair-link` |
| `BASIC_AUTH_USERS` | — | **Obrigatória.** `usuario:$2y$...` (bcrypt) para o HTTP Basic Auth do proxy |

## Atualizar a versão do T3 Code

Altere `T3_VERSION` em `docker-compose.yml` (e o `ARG T3_VERSION` do `Dockerfile`) para a nova
tag de release e faça redeploy no Coolify. Evite rodar `t3 update` dentro do container: a
imagem é pinada por design.

## Backup e migração

Tudo que importa está em `/data`: banco do T3 Code, logins dos agentes (`.claude`, `.codex`,
etc.), projetos e ferramentas. Faça backup do conteúdo do volume `t3-data` (ou copie
`/data` com o container parado). Para migrar, use o mesmo volume em outro servidor.

## Segurança e observações

- O acesso tem senha (Basic Auth no proxy) + pareamento por token de uso único do T3.
  Não é possível usar só a URL para entrar.
- Mantenha o hash bcrypt apenas no Coolify (`BASIC_AUTH_USERS`), não no repositório
  público. A senha em texto puro não é armazenada em lugar nenhum.
- Os agentes rodam com privilégios do usuário `t3` dentro do container: não monte
  `docker.sock` nem credenciais desnecessárias; o isolamento é o container.
- **Não redistribua** o Claude Code embutido na imagem; a instalação é feita em runtime.
- Arquiteturas: `amd64` (`linux-x64`, testada) e `arm64` (`linux-arm64`, prevista no
  Dockerfile).
- Este repositório é um fork de empacotamento, não oficial. O T3 Code oficial não publica
  imagem Docker para servidor; as imagens oficiais são instaladores para desktop/CLI.

## Testado localmente

- Download do release `v0.1.17` e verificação do `SHA256SUMS`.
- `t3 serve --host 127.0.0.1 --port 3773 --base-dir /data` via symlink (como no
  container): SPA e assets respondendo HTTP 200.
- `t3 auth pairing create --base-url https://...`: link `/pair#token=...` gerado.
- `t3 serve` com `T3CODE_HOME` no volume: cria `userdata/`, `worktrees/`, `caches/`.
- O build da imagem em si não foi executado no ambiente de desenvolvimento (sem Docker);
  o primeiro deploy no Coolify é a validação final do `docker build`.

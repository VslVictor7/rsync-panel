# Painel rsync

Painel web para copiar pastas ou arquivos de `qbittorrent/downloads` para outros diretórios do mesmo export NFS. O Go serve a interface React e a API na mesma porta. Nada é removido da origem.

## Rodar no Docker

1. Use um **host Linux com Docker Engine e Compose que suportem `volume.subpath`**. Configure o endereço e o caminho do export no `compose.yaml`. O Docker monta o NFS diretamente; não precisa montar `/mnt/nfs` antes. A pasta `qbittorrent/downloads` já deve existir no export.
2. Copie `.env.example` para `.env` e ajuste o UID/GID numérico usado no OMV. A conta precisa ler a origem e gravar no destino. O padrão é NFSv4.1, que evita o problema de criação de temporários observado com NFSv4.0 e mergerfs neste ambiente. Se já houver um volume configurado para outra versão, configure um volume com nome novo para testar, sem apagar o anterior.
3. Crie `./state` em disco **local**, com escrita para o UID/GID do painel (por padrão, `sudo install -d -m 0700 -o 101000 -g 101000 state`). O SQLite fica em `state/transfers.db`; não coloque esse diretório dentro do NFS.
4. Execute `docker compose up -d` e abra o endereço e a porta publicados no `compose.yaml`. Para rodar uma versão do código local, gere a imagem primeiro com `docker build -t victorvsl7/rsync-panel:latest .`.

A origem é montada **somente para leitura** por padrão. Para habilitar **Nova pasta** também na origem, defina `SOURCE_READ_ONLY=false` no `.env` e recrie o container com `docker compose up -d`; isso libera escrita no mount de downloads para a criação de pastas pelo painel. O painel de destino continua bloqueando `qbittorrent`, que tem um mount separado somente para leitura. O tráfego de cópia passa pelo host Docker.

Para conferir se a busca bloqueia a pasta reservada, execute no host do painel:

```sh
test "$(curl -s -o /dev/null -w '%{http_code}' 'http://127.0.0.1:8089/api/search?side=destination&path=qbittorrent&q=downloads')" = 400
```

O painel não tem login: deixe a porta em loopback e use um túnel SSH para acessar de outro computador, ou use um proxy privado com autenticação. Não exponha a porta diretamente à internet.

A imagem final usa `scratch` e não inclui shell. Use `docker compose logs -f panel` para acompanhar os trabalhos pelo `job_id`. Os logs mostram `validation_ms` antes da cópia, a fase `rsync` e a fase `verify` (ou `verify_and_publish` para arquivos selecionados). O padrão é `LOG_LEVEL=INFO`; `DEBUG` também mostra as consultas automáticas de status.

### Experimentar no Windows sem NFS

Com Docker Desktop em modo Linux, configure `NFS_SOURCE` e `NFS_DESTINATION` no `.env` com duas pastas locais existentes, use `PUID=1000` e `PGID=1000` e crie `state`. Rode `docker compose -f compose.local.yaml up`. A mídia precisa expor modos e IDs POSIX ao container; se o compartilhamento do Windows não suportar o lock ou WAL do SQLite, use WSL ou um volume Docker local em `/data/state`, gravável pelo mesmo UID.

## Usar

- **Nova pasta:** cria uma subpasta na pasta aberta sem mudar a seleção. Usa o UID/GID do painel e `DEST_DIR_MODE`. Se a configuração de atributos falhar após criar a pasta, a interface informa o erro e atualiza a listagem.
- **Organizar no destino:** selecione um item e use **Renomear** ou **Excluir**. Renomear não substitui nomes ocupados. A exclusão é permanente e se limita a arquivos e pastas vazias. Os itens reservados por cópias ativas ou na fila ficam protegidos contra essas alterações.
- **Tema:** escolha **Sistema**, **Claro** ou **Escuro** no cabeçalho. O navegador lembra a preferência.
- **Pesquisar:** o campo em cada painel filtra a pasta aberta. Use **Buscar em subpastas** com pelo menos três caracteres para pesquisar pastas e arquivos pelo nome; o painel indica quando a busca atingiu um limite e devolveu resultados parciais.
- **Pastas selecionadas:** marque de 1 a 500 pastas diretamente dentro da origem aberta. O painel copia cada uma por inteiro, com seu nome original, para o mesmo destino. Se uma pasta falhar, o lote para e o status indica quais foram concluídas.
- **Arquivos selecionados:** marque de 1 a 500 arquivos de uma mesma pasta. Use uma pasta existente como destino ou informe o nome de uma nova subpasta. O painel mostra o caminho final antes da confirmação.
- O navegador lembra as pastas abertas e o modo de cópia. Não guarda marcações nem o nome da nova subpasta. Se uma pasta salva não existir mais, use **Voltar à raiz** naquele painel.
- O painel recusa conflitos identificados antes de iniciar. Para uma pasta inteira, o diretório final deve ser novo; não há mesclagem. Arquivos selecionados são publicados sem substituir nomes existentes: o export de destino precisa permitir hard links dentro do diretório de destino. Esses links são para arquivos **temporários no destino**, nunca para a origem. A cópia ocupa espaço próprio.
- Copie arquivos que já terminaram de baixar. Não altere a origem nem escreva manualmente na pasta nova enquanto ela estiver sendo copiada. Links simbólicos e arquivos especiais não são copiados.
- **Transferências:** até duas cópias simultâneas e oito na fila. Após reiniciar, a fila é retomada, e cópias que estavam rodando ficam como **Interrompidas**. Confira o destino antes de repetir um trabalho interrompido ou com falha: arquivos concluídos e pastas temporárias `.rsync-panel-*` podem permanecer.

### UID, GID e permissões

Os novos itens pertencem ao UID/GID com que o painel roda (`PUID`/`PGID` no Compose, padrão `101000:101000` no NFS). `DEST_DIR_MODE` (padrão `2770`) vale para **toda pasta nova**; `DEST_FILE_MODE` (padrão `0660`), para **todo arquivo copiado**. Use modos octais de três ou quatro dígitos. O modo de diretório deve permitir leitura, escrita e acesso ao dono, para que o painel possa copiar e verificar seu conteúdo.

Essas opções substituem `PRESERVE_OWNERSHIP`: os modos e IDs da origem não são replicados. O painel preserva a data de modificação dos itens copiados, não copia ACLs ou atributos estendidos e não altera os modos ou proprietários de pastas já existentes. Se o NFS não aplicar os atributos configurados, o painel não marca o trabalho como concluído.

Para conferir no OMV, copie um arquivo pequeno para uma subpasta nova pelo painel. Defina `origem` e `copia` com os caminhos e execute no host Linux:

```sh
cmp -- "$origem" "$copia" &&
  test "$(stat -c '%u:%g:%a' -- "$copia")" = '101000:101000:660' &&
  test "$(stat -c '%u:%g:%a' -- "$(dirname -- "$copia")")" = '101000:101000:2770'
```

Repita o pedido para o mesmo arquivo: o painel deve informar o conflito e manter o original e a cópia intactos.

## Desenvolvimento

- `backend/cmd/server`: Go 1.27.4, configuração e servidor HTTP.
- `backend/internal/domain`: modelos e regras de caminhos.
- `backend/internal/application`: casos de uso, fila, reservas e interfaces dos adaptadores.
- `backend/internal/adapters`: HTTP com Huma, filesystem, rsync e histórico SQLite com consultas geradas pelo sqlc.
- `frontend/src/app/transfers` e `frontend/src/features/transfers`: tela e recursos de cópia.
- `frontend/src/generated/api.ts`: cliente, tipos e hooks TanStack Query gerados pelo Orval em um único arquivo. Não edite manualmente.

Com Go 1.27.4 e Node 24 instalados, execute `npm --prefix frontend ci`. Use `make generate` após alterar a API, `make generate-db` com sqlc 1.31.1 após alterar os arquivos SQL, e `make check` para verificar a compilação. O Huma serve a documentação em `/docs` e usa RFC 9457 para erros.

Para iterar na interface no host, `npm --prefix frontend run dev` encaminha `/api` para o painel na porta `8080`. A execução nativa do backend requer Linux com `rsync`, o frontend compilado e caminhos configurados em `SOURCE_DIR` e `DESTINATION_DIR`; em outros sistemas, use Docker.

# Celebra — Birthday Planner


![Prévia do painel Celebra](docs/preview.png)

Aplicação web em Go para organizar aniversários de forma simples e profissional. O painel reúne informações da festa, lista de convidados, confirmações de presença e checklist de preparativos em uma única experiência responsiva.

## Recursos

- **Configuração do evento** com nome, data, horário, local, tema e mensagem.
- **Contagem regressiva** automática para o dia da comemoração.
- **Cadastro em lote** de familiares e amigos, com foto opcional.
- **Controle de presença** com estados pendente, confirmado e não vai.
- **Observações por convidado** para acompanhantes, restrições alimentares e outros detalhes.
- **Filtros rápidos** para visualizar confirmações.
- **Checklist de preparativos** com categorias, progresso e ações de concluir, reabrir ou excluir.
- **Persistência atômica em JSON**, sem dependência de banco de dados.
- **Upload validado** de imagens JPG, PNG e WebP de até 5 MB.
- **Interface acessível e responsiva**, preparada para celular e desktop.
- **Health check**, cabeçalhos de segurança, limites de requisição e timeouts HTTP.
- **Dockerfile multi-stage** e integração contínua com GitHub Actions.

## Tecnologias

- Go 1.22
- `net/http` com roteamento por método
- `html/template` com renderização no servidor
- HTML semântico, CSS responsivo e JavaScript progressivo
- Armazenamento JSON com gravação atômica
- Docker e GitHub Actions

## Executar localmente

```bash
go test ./...
go run .
```

Acesse:

```text
http://localhost:8080
```

Os dados são salvos em `data/store.json`. As fotos ficam em `data/uploads/`.

Para usar outro diretório de dados:

```bash
CELEBRA_DATA_DIR=/caminho/seguro go run .
```

## Executar com Docker

```bash
docker build -t celebra .
docker run --rm -p 8080:8080 -v celebra-data:/app/data celebra
```

Depois, abra `http://localhost:8080`.

## Testes

```bash
go test -race -cover ./...
go vet ./...
```

A suíte cobre os cálculos do painel, validação das opções, normalização de texto, data do evento e iniciais de avatar.

## Estrutura

```text
.
├── .github/workflows/ci.yml
├── data/uploads/.gitkeep
├── docs/preview.png
├── static/
│   ├── app.css
│   └── app.js
├── templates/
│   └── index.html
├── Dockerfile
├── main.go
├── main_test.go
└── README.md
```

## Rotas principais

| Método | Rota | Função |
|---|---|---|
| `GET` | `/` | Painel do aniversário |
| `GET` | `/health` | Estado do serviço |
| `POST` | `/party/update` | Atualizar informações da festa |
| `POST` | `/guests/batch` | Adicionar convidados em lote |
| `POST` | `/guests/update` | Editar um convidado |
| `POST` | `/guests/rsvp` | Atualizar confirmação de presença |
| `POST` | `/guests/delete` | Excluir um convidado |
| `POST` | `/tasks/add` | Adicionar tarefa |
| `POST` | `/tasks/toggle` | Concluir ou reabrir tarefa |
| `POST` | `/tasks/delete` | Excluir tarefa |

## Segurança e uso público

O projeto valida imagens pelo conteúdo, limita o tamanho das requisições, usa permissões restritas nos arquivos de dados, grava o JSON de forma atômica e envia cabeçalhos de segurança. Para publicar como serviço multiusuário, acrescente autenticação, autorização, proteção CSRF e um banco de dados transacional.

## Licença

Distribuído sob a licença MIT.

# CodeAct Agent

Un agente CLI en Go que sigue el paradigma **code-as-action**: en lugar de invocar herramientas fijas mediante esquemas JSON, el agente **genera y ejecuta codigo real** (Go o Bash) para completar tareas, observa la salida e itera hasta terminar.

## Que hace

Dale al agente una tarea en lenguaje natural y hara la siguiente secuencia:

1. Generar un programa en Go o un script en Bash para resolverla.
2. Compilar y ejecutar el codigo.
3. Leer la salida de ejecucion (stdout, stderr, codigo de salida).
4. Si el resultado es incorrecto o incompleto, corregir el codigo e intentarlo de nuevo.
5. Devolver una respuesta final cuando la tarea este completada.

### Tareas de ejemplo

```
> contar todas las lineas de codigo Go en este directorio, agrupadas por paquete
> encontrar todos los archivos mayores a 10MB y listarlos por tamaño
```

## Como usa "code as action"

El patron tradicional de agentes mapea las intenciones del usuario a un conjunto fijo de herramientas mediante llamadas JSON estructuradas. CodeAct reemplaza eso por **codigo ejecutable**:

| Agente tradicional         | Agente CodeAct                               |
| -------------------------- | -------------------------------------------- |
| Llamada JSON: `readFile`   | `os.ReadFile(...)` en Go                     |
| Llamada JSON: `search`     | `grep -r ...` en Bash                        |
| Esquema de herramientas fijo | Lenguaje completo (bucles, condicionales, composicion) |

El LLM produce bloques de codigo con fences (` ```go ` o ` ```bash `). El ejecutor los compila/ejecuta y devuelve stdout/stderr a la conversacion. Esto permite que el agente componga logica arbitraria de multiples pasos en una sola accion y se autocorrija ante errores de compilacion o de ejecucion.

## Arquitectura

```
┌───────────┐       ┌──────────┐       ┌──────────┐
│  CLI usuario│──────▶│  Agente  │──────▶│   LLM    │
│ (REPL o    │◀──────│   loop   │◀──────│ (Gemini) │
│ one-shot)  │       │          │       │          │
└───────────┘       └────┬─────┘       └──────────┘
                         │
                    ┌────▼─────┐
                    │ Executor │
                    │ (go run  │
                    │  / bash) │
                    └──────────┘
```

- **`internal/llm`** — Cliente HTTP crudo para la API de Google Gemini. Cero dependencias externas.
- **`internal/executor`** — Escribe el codigo generado en archivos temporales y ejecuta `go run` o `bash -e`. Aplica un timeout por ejecucion y trunca salidas grandes.
- **`internal/agent`** — Bucle CodeAct. Gestiona el historial de conversacion, extrae bloques de codigo con una regex, delega al ejecutor y devuelve resultados al LLM.
- **`cmd/agent`** — Punto de entrada CLI con modo REPL interactivo y modo one-shot.

## Compilar y ejecutar

### Requisitos

- **Go 1.21+**
- **API key de Gemini**

### Configuracion

```bash
# Clonar / descomprimir el proyecto
cd codeact-agent

# Definir tu API key
export GEMINI_API_KEY="your-api-key-here"

# Compilar
go build -o codeact ./cmd/agent/
```

### Uso

**REPL interactivo:**

```bash
./codeact
```

**One-shot:**

```bash
./codeact "listar todos los comentarios TODO en el directorio actual"
```

**Con opciones:**

```bash
./codeact \
  --model gemini-2.5-flash \
  --max-iter 5 \
  --timeout 60s \
  --dir /path/to/project \
  "encontrar las 5 funciones mas grandes por cantidad de lineas"
```

### Flags

| Flag          | Valor por defecto    | Descripcion                      |
| ------------- | -------------------- | -------------------------------- |
| `--model`     | `gemini-2.5-flash`   | ID del modelo Gemini             |
| `--max-iter`  | `10`                 | Maximo de iteraciones del agente |
| `--timeout`   | `30s`                | Timeout por ejecucion            |
| `--dir`       | `.`                  | Directorio de trabajo del codigo |

## Solucion de problemas

### Error de Gemini: cuota excedida o problema de facturacion

Si ves un error como:

```text
API error (status 429): ... "Resource has been exhausted ..."
```

la solicitud llega correctamente a Gemini, pero la cuenta asociada a tu API key excedio su cuota o tiene problemas de facturacion.

Solucion:

1. Revisa cuota y facturacion en Google AI Studio / Google Cloud Console.
2. Asegurate de que `GEMINI_API_KEY` pertenezca al proyecto correcto.
3. Exporta de nuevo la clave en tu shell y vuelve a ejecutar.

```bash
export GEMINI_API_KEY="your-api-key-here"
./codeact "crea un hola mundo en go"
```

## Decisiones de diseño

- **Cero dependencias externas.** El cliente LLM usa `net/http` directamente. Esto mantiene el binario autocontenido y evita el desgaste por cambios de version del SDK.
- **Ejecucion dual Go + Bash.** Go para procesamiento complejo de datos (seguridad de tipos, libreria estandar); Bash para operaciones rapidas de sistema. El LLM elige la herramienta adecuada.
- **Bucle de retroalimentacion con autocorreccion.** Los errores de compilacion y de ejecucion se devuelven de forma literal, para que el agente pueda corregir su propio codigo; una ventaja central de CodeAct frente a la generacion one-shot.

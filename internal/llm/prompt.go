package llm

import (
	"bytes"
	"fmt"
	"html/template"
)

type PromptData struct {
	Filename string
	Text     string
}

// analysisTemplate es el prompt principal para el analisis de documentos
// Principios del diseño del prompt:
// - Rol explícito: el LLM sabe qué esperar
// - Estructura de output definida: facilita parsing futuro
// - Idioma: español (qwen2.5 es multilingüe, responde en el idioma del prompt)
const analysisTemplate = `Eres un asistente especializado en análisis de documentos. 
Analiza el siguiente documento y proporciona un resumen estructurado.

Nombre del archivo: {{.Filename}}

CONTENIDO DEL DOCUMENTO:
---
{{.Text}}
---

Por favor proporciona:
1. **Resumen ejecutivo**: 2-3 oraciones con la idea principal del documento.
2. **Puntos clave**: Lista de los 3-5 puntos más importantes.
3. **Tipo de documento**: Clasifica el documento (contrato, informe, factura, manual, etc.).
4. **Información relevante**: Fechas, nombres, números o datos críticos mencionados.
5. **Conclusión**: Una oración final sobre la utilidad o propósito del documento.

Responde en el mismo idioma que el documento.`

// Compiler-time chec: parseamos el template al iniciar el programa
// si falla, falla en startup no en runtime
var compileAnalysisTemplate = template.Must(template.New("analysis").Parse(analysisTemplate))

// construye el prompt final
// trunca el texto si excede maxChars para no saturar el context window del llm

// qwen2.5:14b tiene 128K tokens de contexto
// ~4 chars/token en esp -> 128K ~~ 512K chars
// usamos 80k como limite conservador
func BuildAnalysisPrompt(data PromptData) (string, error) {
	const maxChars = 80_000
	if len(data.Text) > maxChars {
		data.Text = data.Text[:maxChars] + "\n\n[...texto truncado por longitud...]"
	}

	var buf bytes.Buffer
	if err := compileAnalysisTemplate.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("build analysis prompt: execute template: %w", err)
	}
	return buf.String(), nil
}

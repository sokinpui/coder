package prompt

import _ "embed"

const (
	ProjectSourceCodeHeader = "<project_source_code>\n"
	ProjectSourceCodeFooter = "</project_source_code>"
)

//go:embed Instructions.txt
var Instructions string

//go:embed titleGenerate.txt
var TitleGenerationPrompt string

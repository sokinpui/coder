package prompt

import _ "embed"

//go:embed Instructions.txt
var Instructions string

//go:embed webfetchExtract.txt
var WebFetchExtractPrompt string

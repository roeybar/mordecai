// Package tools exposes the MCP tools of the reference adapter and routes (docs/EXPOSITION.md sections 1.1-1.3, 2.1-2.2, 4.1-4.2 and 6.2-6.3).
package tools

const (
	NameMakeWordset  = "make-wordset"
	NameTranslate    = "translate"
	NameCheck        = "check-translation"
	NameListWordsets = "list-wordsets"
	NameReadWordset  = "read-wordset"
)

const RepairLoop = "If check-translation reports any applicable_missing index, revise your translation so each listed pair's target appears, then submit it to check-translation again. Mordecai never repairs text."
const DescMakeWordset = "Create a private, expiring job wordset of locked English/Hebrew terms."
const DescTranslate = "Prepare short English or Hebrew text, private locked terms and fixed rules for you to translate in this session. This tool does not translate the text. " + RepairLoop
const DescCheck = "Check a session-written translation for locked-term presence. This tool does not translate, repair or store the translation. " + RepairLoop
const DescListWordsets = "List your saved wordsets that have not expired: id, job id, entry count and times. Returns no terms."
const DescReadWordset = "Read one of your saved wordsets, with every locked English/Hebrew pair in stored order."

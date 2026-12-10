package tools

import "encoding/json"

func inputSchema(name string) json.RawMessage {
	switch name {
	case NameMakeWordset:
		return json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"job_id":{"type":"string","minLength":1,"maxLength":128},"languages":{"type":"array","minItems":2,"maxItems":2,"items":{"type":"string","minLength":2,"maxLength":35},"default":["en","he"],"description":"Two different language tags for the two sides of each pair, for example [\"en\",\"he\"] (the default). English and Hebrew follow the reference rules; any other tag uses the generic rules."},"entries":{"type":"array","minItems":1,"maxItems":100,"items":{"type":"object","minProperties":2,"maxProperties":2,"additionalProperties":{"type":"string","minLength":1,"maxLength":512}},"description":"Locked pairs. Each object has exactly two keys: the two language tags."},"expires_in":{"type":"integer","minimum":60,"maximum":604800,"default":86400},"correlation_id":{"type":["string","null"],"maxLength":512}},"required":["job_id","entries"]}`)
	case NameTranslate:
		return json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"text":{"type":"string","minLength":1,"maxLength":2000},"wordset_id":{"type":"string","pattern":"^ws_[0-9a-f]{32}$"},"direction":{"type":"string","default":"auto","description":"\"auto\" (English/Hebrew wordsets only) or \"<source tag>2<target tag>\", for example \"en2he\" or \"el2ru\"."},"context":{"type":["string","null"],"maxLength":2000},"domain":{"type":["string","null"],"maxLength":128},"output_niqqud":{"type":"boolean","default":true},"correlation_id":{"type":["string","null"],"maxLength":512}},"required":["text","wordset_id"]}`)
	case NameCheck:
		return json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"text":{"type":"string","minLength":1,"maxLength":2000},"translation":{"type":"string","maxLength":2000},"wordset_id":{"type":"string","pattern":"^ws_[0-9a-f]{32}$"},"direction":{"type":"string","default":"auto","description":"\"auto\" (English/Hebrew wordsets only) or \"<source tag>2<target tag>\", for example \"en2he\" or \"el2ru\"."},"correlation_id":{"type":["string","null"],"maxLength":512}},"required":["text","translation","wordset_id"]}`)
	case NameListWordsets:
		return json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{}}`)
	case NameReadWordset:
		return json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"wordset_id":{"type":"string","pattern":"^ws_[0-9a-f]{32}$"}},"required":["wordset_id"]}`)
	default:
		return nil
	}
}

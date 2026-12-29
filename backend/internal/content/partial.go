package content

import "encoding/json"

// Partial reads the fields that have arrived so far from an unfinished JSON
// object with text values. It is only for showing progress: the finished
// answer goes through Parse and Validate.
func Partial(raw string) Content {
	const (
		beforeKey = iota
		inKey
		beforeValue
		inValue
	)
	state := beforeKey
	complete := 0     // end of the last finished value
	escapeStart := -1 // start of an escape sequence that is not finished
	escapeLength := 0 // its full length, 2 or 6 bytes
	for i := 0; i < len(raw); i++ {
		char := raw[i]
		if escapeStart >= 0 {
			if i == escapeStart+1 && char == 'u' {
				escapeLength = 6
			}
			if i == escapeStart+escapeLength-1 {
				escapeStart = -1
			}
			continue
		}
		inString := state == inKey || state == inValue
		switch {
		case inString && char == '\\':
			escapeStart, escapeLength = i, 2
		case inString && char == '"' && state == inKey:
			state = beforeValue
		case inString && char == '"':
			state = beforeKey
			complete = i + 1
		case char == '"' && state == beforeKey:
			state = inKey
		case char == '"':
			state = inValue
		}
	}

	var closed string
	switch {
	case state == inValue && escapeStart >= 0:
		closed = raw[:escapeStart] + `"}`
	case state == inValue:
		closed = raw + `"}`
	case complete > 0:
		closed = raw[:complete] + "}"
	}
	var content Content
	if json.Unmarshal([]byte(closed), &content) != nil {
		return Content{}
	}
	return content
}

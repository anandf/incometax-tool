package itrjson

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// ValidateAgainstSchema validates docBytes against a JSON Schema document (Draft-04/07/2020-12 subset)
// completely offline, supporting internal $ref, type, required, properties, additionalProperties,
// items, minItems, maxItems, enum, const, pattern, minLength, maxLength, minimum, maximum, allOf, anyOf, oneOf.
func ValidateAgainstSchema(docBytes, schemaBytes []byte) ([]Finding, error) {
	var doc any
	if err := json.Unmarshal(docBytes, &doc); err != nil {
		return nil, fmt.Errorf("parse JSON document: %w", err)
	}
	var schema map[string]any
	if err := json.Unmarshal(schemaBytes, &schema); err != nil {
		return nil, fmt.Errorf("parse JSON schema: %w", err)
	}

	v := &schemaValidator{root: schema}
	v.validate(doc, schema, "$", 0)
	return v.findings, nil
}

type schemaValidator struct {
	root     map[string]any
	findings []Finding
}

func (v *schemaValidator) addError(path, msg string) {
	v.findings = append(v.findings, Finding{
		Severity: SeverityError,
		Section:  "Schema",
		Path:     path,
		Message:  msg,
	})
}

func (v *schemaValidator) resolveRef(ref string) (map[string]any, bool) {
	if !strings.HasPrefix(ref, "#/") {
		return nil, false
	}
	parts := strings.Split(strings.TrimPrefix(ref, "#/"), "/")
	var cur any = v.root
	for _, p := range parts {
		p = strings.ReplaceAll(strings.ReplaceAll(p, "~1", "/"), "~0", "~")
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = m[p]
		if !ok {
			return nil, false
		}
	}
	res, ok := cur.(map[string]any)
	return res, ok
}

func (v *schemaValidator) validate(val any, schema map[string]any, path string, depth int) {
	if schema == nil || depth > 64 {
		return
	}
	if ref, ok := schema["$ref"].(string); ok {
		if target, ok := v.resolveRef(ref); ok {
			v.validate(val, target, path, depth+1)
		}
		return
	}

	// Combinators.
	if allOf, ok := schema["allOf"].([]any); ok {
		for _, sub := range allOf {
			if sm, ok := sub.(map[string]any); ok {
				v.validate(val, sm, path, depth+1)
			}
		}
	}
	if anyOf, ok := schema["anyOf"].([]any); ok && len(anyOf) > 0 {
		matched := false
		for _, sub := range anyOf {
			if sm, ok := sub.(map[string]any); ok {
				subV := &schemaValidator{root: v.root}
				subV.validate(val, sm, path, depth+1)
				if len(subV.findings) == 0 {
					matched = true
					break
				}
			}
		}
		if !matched {
			v.addError(path, "value does not match any allowed schema in anyOf")
		}
	}
	if oneOf, ok := schema["oneOf"].([]any); ok && len(oneOf) > 0 {
		matches := 0
		for _, sub := range oneOf {
			if sm, ok := sub.(map[string]any); ok {
				subV := &schemaValidator{root: v.root}
				subV.validate(val, sm, path, depth+1)
				if len(subV.findings) == 0 {
					matches++
				}
			}
		}
		if matches != 1 {
			v.addError(path, fmt.Sprintf("value matched %d schemas in oneOf (expected exactly 1)", matches))
		}
	}

	// enum / const.
	if c, exists := schema["const"]; exists {
		if !jsonEqual(val, c) {
			v.addError(path, fmt.Sprintf("value %v does not equal const %v", val, c))
			return
		}
	}
	if enumVals, ok := schema["enum"].([]any); ok {
		okMatch := false
		for _, ev := range enumVals {
			if jsonEqual(val, ev) {
				okMatch = true
				break
			}
		}
		if !okMatch {
			v.addError(path, fmt.Sprintf("value %v is not in allowed enum %v", val, enumVals))
		}
	}

	// type check.
	if tRaw, ok := schema["type"]; ok {
		if !matchesType(val, tRaw) {
			v.addError(path, fmt.Sprintf("expected type %v, got %s", tRaw, jsonTypeName(val)))
			return
		}
	}

	switch x := val.(type) {
	case string:
		if minLen, ok := numVal(schema["minLength"]); ok && float64(len([]rune(x))) < minLen {
			v.addError(path, fmt.Sprintf("string length %d is less than minLength %.0f", len([]rune(x)), minLen))
		}
		if maxLen, ok := numVal(schema["maxLength"]); ok && float64(len([]rune(x))) > maxLen {
			v.addError(path, fmt.Sprintf("string length %d exceeds maxLength %.0f", len([]rune(x)), maxLen))
		}
		if pat, ok := schema["pattern"].(string); ok {
			if re, err := regexp.Compile(pat); err == nil {
				if !re.MatchString(x) {
					v.addError(path, fmt.Sprintf("value %q does not match pattern %q", x, pat))
				}
			}
		}

	case float64:
		if minVal, ok := numVal(schema["minimum"]); ok {
			if excl, isBool := schema["exclusiveMinimum"].(bool); isBool && excl {
				if x <= minVal {
					v.addError(path, fmt.Sprintf("value %v must be greater than %v", x, minVal))
				}
			} else if x < minVal {
				v.addError(path, fmt.Sprintf("value %v is less than minimum %v", x, minVal))
			}
		}
		if exclMin, ok := numVal(schema["exclusiveMinimum"]); ok {
			if _, isBool := schema["exclusiveMinimum"].(bool); !isBool && x <= exclMin {
				v.addError(path, fmt.Sprintf("value %v must be greater than %v", x, exclMin))
			}
		}
		if maxVal, ok := numVal(schema["maximum"]); ok {
			if excl, isBool := schema["exclusiveMaximum"].(bool); isBool && excl {
				if x >= maxVal {
					v.addError(path, fmt.Sprintf("value %v must be less than %v", x, maxVal))
				}
			} else if x > maxVal {
				v.addError(path, fmt.Sprintf("value %v exceeds maximum %v", x, maxVal))
			}
		}
		if exclMax, ok := numVal(schema["exclusiveMaximum"]); ok {
			if _, isBool := schema["exclusiveMaximum"].(bool); !isBool && x >= exclMax {
				v.addError(path, fmt.Sprintf("value %v must be less than %v", x, exclMax))
			}
		}
		if mult, ok := numVal(schema["multipleOf"]); ok && mult > 0 {
			rem := math.Mod(math.Abs(x), mult)
			if rem > 1e-6 && math.Abs(rem-mult) > 1e-6 {
				v.addError(path, fmt.Sprintf("value %v is not a multiple of %v", x, mult))
			}
		}
		if pat, ok := schema["pattern"].(string); ok {
			if re, err := regexp.Compile(pat); err == nil {
				numStr := strconv.FormatFloat(x, 'f', -1, 64)
				if !re.MatchString(numStr) {
					v.addError(path, fmt.Sprintf("numeric value %q does not match pattern %q", numStr, pat))
				}
			}
		}

	case []any:
		if minItems, ok := numVal(schema["minItems"]); ok && float64(len(x)) < minItems {
			v.addError(path, fmt.Sprintf("array length %d is less than minItems %.0f", len(x), minItems))
		}
		if maxItems, ok := numVal(schema["maxItems"]); ok && float64(len(x)) > maxItems {
			v.addError(path, fmt.Sprintf("array length %d exceeds maxItems %.0f", len(x), maxItems))
		}
		if itemSchema, ok := schema["items"].(map[string]any); ok {
			for i, item := range x {
				v.validate(item, itemSchema, fmt.Sprintf("%s[%d]", path, i), depth+1)
			}
		}

	case map[string]any:
		if reqRaw, ok := schema["required"].([]any); ok {
			for _, r := range reqRaw {
				key, _ := r.(string)
				if _, exists := x[key]; !exists {
					v.addError(path, fmt.Sprintf("missing required property %q", key))
				}
			}
		}
		props, _ := schema["properties"].(map[string]any)
		for k, propVal := range x {
			childPath := path + "." + k
			if props != nil {
				if pSchema, exists := props[k].(map[string]any); exists {
					v.validate(propVal, pSchema, childPath, depth+1)
					continue
				}
			}
			if addProps, exists := schema["additionalProperties"]; exists {
				switch ap := addProps.(type) {
				case bool:
					if !ap {
						v.addError(childPath, fmt.Sprintf("unexpected additional property %q", k))
					}
				case map[string]any:
					v.validate(propVal, ap, childPath, depth+1)
				}
			}
		}
	}
}

func matchesType(val any, tRaw any) bool {
	checkOne := func(t string) bool {
		switch t {
		case "null":
			return val == nil
		case "boolean":
			_, ok := val.(bool)
			return ok
		case "string":
			_, ok := val.(string)
			return ok
		case "number":
			_, ok := val.(float64)
			return ok
		case "integer":
			f, ok := val.(float64)
			return ok && math.Trunc(f) == f
		case "array":
			_, ok := val.([]any)
			return ok
		case "object":
			_, ok := val.(map[string]any)
			return ok
		default:
			return true
		}
	}
	switch t := tRaw.(type) {
	case string:
		return checkOne(t)
	case []any:
		for _, item := range t {
			if s, ok := item.(string); ok && checkOne(s) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

func jsonTypeName(val any) string {
	switch x := val.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case float64:
		if math.Trunc(x) == x {
			return "integer"
		}
		return "number"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return fmt.Sprintf("%T", val)
	}
}

func numVal(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func jsonEqual(a, b any) bool {
	ab, err1 := json.Marshal(a)
	bb, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && string(ab) == string(bb)
}

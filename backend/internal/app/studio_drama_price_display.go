package app

import (
	"bytes"
	"encoding/json"
	"math/big"
	"strconv"
)

type studioDramaPublicPrice struct {
	Status        string            `json:"status"`
	Version       string            `json:"version"`
	RateUnit      string            `json:"rate_unit"`
	Rates         map[string]string `json:"rates"`
	MinimumCharge string            `json:"minimum_charge_points"`
	Tiers         []struct {
		Otherwise  bool              `json:"otherwise"`
		RateUnit   string            `json:"rate_unit"`
		Rates      map[string]string `json:"rates"`
		Conditions []struct {
			Dimension string `json:"dimension"`
			Operator  string `json:"operator"`
			Tokens    string `json:"tokens"`
		} `json:"conditions"`
	} `json:"tiers"`
	UsageSchema map[string]struct {
		Type string   `json:"type"`
		Unit string   `json:"unit"`
		Enum []string `json:"enum"`
	} `json:"usage_schema"`
	DisplayItems []struct {
		Basis         string         `json:"basis"`
		Amount        string         `json:"amount"`
		RateUnit      string         `json:"rate_unit"`
		Dimension     string         `json:"dimension"`
		Specification map[string]any `json:"specification"`
		Usage         map[string]any `json:"usage"`
	} `json:"display_items"`
}

func studioDramaReadPublicPrice(raw json.RawMessage) (studioDramaPublicPrice, bool) {
	var price studioDramaPublicPrice
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	err := decoder.Decode(&price)
	return price, err == nil && price.Version != "" && (price.Status == "available" || price.Status == "usage_dependent")
}

func studioDramaPriceNumber(value string) (*big.Rat, bool) {
	if len(value) == 0 || len(value) > 128 {
		return nil, false
	}
	decimal := false
	for i, ch := range value {
		if ch == '.' && !decimal && i > 0 && i < len(value)-1 {
			decimal = true
			continue
		}
		if ch < '0' || ch > '9' {
			return nil, false
		}
	}
	return new(big.Rat).SetString(value)
}

// Public prices already include the payer's sales factor. This estimates normal
// uncached text usage without interpreting provider expressions or setting a limit.
func studioDramaTextPrice(raw json.RawMessage, inputTokens, outputTokens int64) (*big.Rat, bool) {
	price, ok := studioDramaReadPublicPrice(raw)
	if !ok || inputTokens < 0 || outputTokens < 0 {
		return nil, false
	}
	rates, unit := price.Rates, price.RateUnit
	if len(price.Tiers) > 0 {
		found := false
		for _, tier := range price.Tiers {
			if tier.Otherwise && len(tier.Conditions) != 0 {
				return nil, false
			}
			// Platform uses otherwise=false for a sole unconditional tier.
			unconditional := len(tier.Conditions) == 0 && !tier.Otherwise
			if unconditional && len(price.Tiers) != 1 {
				return nil, false
			}
			matches := tier.Otherwise || unconditional || len(tier.Conditions) > 0
			for _, condition := range tier.Conditions {
				var tokens int64
				switch condition.Dimension {
				case "input_total", "input_billable":
					tokens = inputTokens
				case "output":
					tokens = outputTokens
				default:
					return nil, false
				}
				threshold, valid := studioDramaPriceNumber(condition.Tokens)
				if !valid || !threshold.IsInt() {
					return nil, false
				}
				comparison := new(big.Rat).SetInt64(tokens).Cmp(threshold)
				var satisfied bool
				switch condition.Operator {
				case "<":
					satisfied = comparison < 0
				case "<=":
					satisfied = comparison <= 0
				case ">":
					satisfied = comparison > 0
				case ">=":
					satisfied = comparison >= 0
				default:
					return nil, false
				}
				matches = matches && satisfied
			}
			if matches {
				rates, unit, found = tier.Rates, tier.RateUnit, true
				break
			}
		}
		if !found {
			return nil, false
		}
	}
	var amount *big.Rat
	switch unit {
	case "call":
		amount, ok = studioDramaPriceNumber(rates["call"])
	case "million_tokens":
		inputRate, validInput := studioDramaPriceNumber(rates["input"])
		outputRate, validOutput := studioDramaPriceNumber(rates["output"])
		if !validInput || !validOutput {
			return nil, false
		}
		amount = new(big.Rat).Add(new(big.Rat).Mul(inputRate, new(big.Rat).SetInt64(inputTokens)), new(big.Rat).Mul(outputRate, new(big.Rat).SetInt64(outputTokens)))
		amount.Quo(amount, big.NewRat(1_000_000, 1))
	default:
		return nil, false
	}
	if !ok {
		return nil, false
	}
	if price.MinimumCharge != "" {
		minimum, valid := studioDramaPriceNumber(price.MinimumCharge)
		if !valid {
			return nil, false
		}
		if amount.Cmp(minimum) < 0 {
			amount = minimum
		}
	}
	return amount, true
}

func studioDramaUsageNumber(value any) (*big.Rat, bool) {
	switch value := value.(type) {
	case string:
		return studioDramaPriceNumber(value)
	case json.Number:
		return studioDramaPriceNumber(string(value))
	case int:
		return studioDramaPriceNumber(strconv.Itoa(value))
	case int64:
		return studioDramaPriceNumber(strconv.FormatInt(value, 10))
	case float64:
		return studioDramaPriceNumber(strconv.FormatFloat(value, 'f', -1, 64))
	default:
		return nil, false
	}
}

func studioDramaUsageEqual(left, right any) bool {
	if a, ok := left.(bool); ok {
		b, same := right.(bool)
		return same && a == b
	}
	if a, ok := left.(string); ok {
		if b, same := right.(string); same && a == b {
			return true
		}
	}
	a, validA := studioDramaUsageNumber(left)
	b, validB := studioDramaUsageNumber(right)
	return validA && validB && a.Cmp(b) == 0
}

// Only published unit projections can be multiplied. Example prices apply to
// exactly their declared usage, and missing numeric facts never become zero.
func studioDramaMediaDisplayPrice(raw json.RawMessage, facts map[string]any) (*big.Rat, bool) {
	price, ok := studioDramaReadPublicPrice(raw)
	if !ok {
		return nil, false
	}
	for key, field := range price.UsageSchema {
		value, present := facts[key]
		if !present {
			return nil, false
		}
		switch {
		case len(field.Enum) > 0:
			text, valid := value.(string)
			found := false
			for _, option := range field.Enum {
				found = found || option == text
			}
			if !valid || !found {
				return nil, false
			}
		case field.Type == "number":
			if _, valid := studioDramaUsageNumber(value); !valid {
				return nil, false
			}
		case field.Type == "boolean":
			if _, valid := value.(bool); !valid {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	var result *big.Rat
	for _, item := range price.DisplayItems {
		matches := true
		for key, field := range price.UsageSchema {
			if len(field.Enum) > 0 || field.Type == "boolean" {
				_, declared := item.Specification[key]
				matches = matches && declared
			}
		}
		for key, value := range item.Specification {
			actual, present := facts[key]
			matches = matches && present && studioDramaUsageEqual(value, actual)
		}
		if !matches {
			continue
		}
		amount, valid := studioDramaPriceNumber(item.Amount)
		if !valid {
			return nil, false
		}
		switch item.Basis {
		case "unit":
			if item.RateUnit == "call" && item.Dimension == "call" ||
				item.RateUnit == "count" && item.Dimension == "requests" && len(price.UsageSchema) == 0 && facts["requests"] == 1 {
				break
			}
			field, declared := price.UsageSchema[item.Dimension]
			quantity, supplied := studioDramaUsageNumber(facts[item.Dimension])
			if !declared || field.Type != "number" || !supplied {
				continue
			}
			if item.RateUnit == "million_tokens" && field.Unit == "token" {
				quantity.Quo(quantity, big.NewRat(1_000_000, 1))
			} else if item.RateUnit != field.Unit || (field.Unit != "second" && field.Unit != "count" && field.Unit != "credit") {
				continue
			}
			amount.Mul(amount, quantity)
		case "example":
			if len(item.Usage) == 0 {
				continue
			}
			for key, value := range item.Usage {
				actual, present := facts[key]
				matches = matches && present && studioDramaUsageEqual(value, actual)
			}
			for key := range price.UsageSchema {
				_, present := item.Usage[key]
				matches = matches && present
			}
			if !matches {
				continue
			}
		default:
			continue
		}
		if result != nil && result.Cmp(amount) != 0 {
			return nil, false
		}
		result = amount
	}
	return result, result != nil
}

package manualllm

import (
	"context"
	"sort"
	"strings"

	"github.com/uvwt/agentdock/internal/redact"
)

// layeredDetector 把两层检测合在一起，和 Magpie 的做法一致：
//
//   - 规则层（internal/redact，从 Magpie 移植）：邮箱、手机号、证件号、银行卡、
//     各类密钥有确定形状，一定能认出，且与模型是否加载无关；
//   - 模型层（AstrLink Guard）：不规则的人名、地址，以及规则没覆盖到的写法。
//
// 只接模型会漏掉孤立的号码——模型需要上下文才判得准，而一条 11 位数字单独出现时
// 它常常不报。规则层补上这一类，模型继续负责规则认不出的。
//
// 两层重叠时以规则为准：同一个值不该在两个层里得到不同的 kind。区间合并遵循
// Magpie 的规则——起点靠前者优先，同起点取更长的。
type layeredDetector struct {
	model privacyDetector
}

func (d layeredDetector) find(ctx context.Context, texts []string) ([][]privacySpan, error) {
	// 规则层先算，且不因模型不可用而放弃：模型没装好时，规则认得出的值照样要遮。
	// 模型失败只在它真的什么都没给出时才算这次检测失败——开关打开就是要求脱敏，
	// 不能因为模型坏掉就退回"只遮规则认得的"。
	modelSpans, err := d.model.find(ctx, texts)
	if err != nil || len(modelSpans) != len(texts) {
		return nil, errPrivacy
	}
	out := make([][]privacySpan, len(texts))
	for i, text := range texts {
		rules := ruleSpans(text)
		out[i] = mergeDetected(rules, modelSpans[i])
	}
	return out, nil
}

// ruleSpans 用 Magpie 的规则层找一遍。规则层不生成占位符，也不留状态：它只看
// 文本本身，所以同样的文本每次得到同样的区间。
func ruleSpans(text string) []privacySpan {
	found := redact.Find(text, redact.Options{Secrets: true, Personal: true})
	spans := make([]privacySpan, 0, len(found))
	for _, f := range found {
		spans = append(spans, privacySpan{
			start: f.Start, end: f.End, label: strings.ToUpper(f.Label), score: f.Score,
		})
	}
	return spans
}

// mergeDetected 合并两层的命中：按起点排序，同起点取更长的，重叠的后来者丢弃。
// 规则层的区间先入，所以同一个值以规则的 kind 为准。
func mergeDetected(rules, model []privacySpan) []privacySpan {
	all := make([]privacySpan, 0, len(rules)+len(model))
	all = append(all, rules...)
	all = append(all, model...)
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].start != all[j].start {
			return all[i].start < all[j].start
		}
		return all[i].end > all[j].end
	})
	out := all[:0]
	next := 0
	for _, span := range all {
		if span.start < next || span.end <= span.start {
			continue
		}
		next = span.end
		out = append(out, span)
	}
	return out
}

package manualllm

import "context"

// SpanFinder 是检测器对外的形状：文本进，区间出。仅用于把测试夹具接到
// 只经过 App 层的接线测试上；生产路径始终用 rules + AstrLink Guard。
type SpanFinder interface {
	Find(ctx context.Context, texts []string) ([][]Span, error)
}

// Span 是检测结果的一个区间，起止为字节偏移。
type Span struct {
	Start int
	End   int
	Label string
}

// SetDetectorForTest 把隐私检测换成 finder。测试专用：它不校验模型文件，
// 也不经过分层检测，只为在不装模型的机器上验证上层接线。
func (b *Broker) SetDetectorForTest(finder SpanFinder) {
	if b == nil || b.privacy == nil || finder == nil {
		return
	}
	b.privacy.detector = spanFinderAdapter{finder}
}

// spanFinderAdapter 把对外的 SpanFinder 适配成内部的 privacyDetector。
type spanFinderAdapter struct{ finder SpanFinder }

func (a spanFinderAdapter) find(ctx context.Context, texts []string) ([][]privacySpan, error) {
	spans, err := a.finder.Find(ctx, texts)
	if err != nil {
		return nil, err
	}
	out := make([][]privacySpan, len(spans))
	for i, row := range spans {
		for _, span := range row {
			out[i] = append(out[i], privacySpan{start: span.Start, end: span.End, label: span.Label})
		}
	}
	return out, nil
}

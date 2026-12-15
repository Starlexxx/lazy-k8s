package panels

import (
	"github.com/Starlexxx/lazy-k8s/internal/ui/theme"
	"github.com/Starlexxx/lazy-k8s/internal/utils"
)

const (
	maxCompactWidth = 80
	maxWideWidth    = 120

	cursorPrefix = "> "
	rowIndent    = "  "
	columnGap    = " "

	minNameWidth     = 10
	namespaceWidth   = 15
	ageWidth         = 8
	statusWidth      = 10
	shortStatusWidth = 8
	readyCountWidth  = 7
	capacityWidth    = 8
	summaryWidth     = 18

	cpuWidth     = 5
	memoryWidth  = 6
	metricsWidth = len(columnGap) + cpuWidth + len(columnGap) + memoryWidth

	compactSuffixMargins = 2 * len(columnGap)
	compactStatusReserve = statusWidth + compactSuffixMargins
	compactReadyReserve  = readyCountWidth + len(rowIndent) + len(columnGap)
	defaultNameReserve   = compactStatusReserve + len(rowIndent) + len(columnGap)
	readyAndAgeReserve   = 22
	summaryAndAgeReserve = 35
)

func (b *BasePanel) wide() bool {
	return b.width > maxCompactWidth
}

func (b *BasePanel) extraWide() bool {
	return b.width > maxWideWidth
}

func (b *BasePanel) showNamespace() bool {
	return b.allNs && b.extraWide()
}

func (b *BasePanel) namespaceColumn(namespace string) string {
	if !b.showNamespace() {
		return ""
	}

	return columnGap + utils.Truncate(namespace, namespaceWidth)
}

func (b *BasePanel) namespacedNameWidth(reserved int) int {
	if b.showNamespace() {
		reserved += len(columnGap) + namespaceWidth
	}

	return max(b.width-reserved, minNameWidth)
}

func (b *BasePanel) compactName(prefix, name string, suffixReserve int) string {
	line := prefix + utils.Truncate(name, b.width-defaultNameReserve)

	return utils.PadRight(line, b.width-suffixReserve)
}

func cell(value string, width int) string {
	return utils.PadRight(utils.Truncate(value, width), width)
}

// Table rows reserve the cursor, a separator before each column and a trailing space.
func tableReserve(hasMetrics bool, columns ...int) int {
	width := len(rowIndent) + len(columnGap)
	for _, column := range columns {
		width += len(columnGap) + column
	}

	if hasMetrics {
		width += metricsWidth
	}

	return width
}

func metricsHeader() string {
	return columnGap + utils.PadLeft("CPU", cpuWidth) +
		columnGap + utils.PadLeft("MEM", memoryWidth)
}

func metricsColumns(styles *theme.Styles, cpu, memory int64) string {
	return columnGap + styles.Muted.Render(utils.PadLeft(utils.FormatCPU(cpu), cpuWidth)) +
		columnGap + styles.Muted.Render(utils.PadLeft(utils.FormatMemory(memory), memoryWidth))
}

func (b *BasePanel) compactMetricRow(
	prefix, name, metrics string,
	nameReserve, statusReserve int,
) string {
	if metrics != "" {
		nameReserve = defaultNameReserve + metricsWidth
		statusReserve = compactStatusReserve + metricsWidth
	}

	line := prefix + utils.Truncate(name, max(b.width-nameReserve, minNameWidth))

	return utils.PadRight(line, b.width-statusReserve) + metrics
}

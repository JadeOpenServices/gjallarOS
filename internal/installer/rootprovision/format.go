package rootprovision

import (
	"context"

	"github.com/JadeOpenServices/gjallarOS/internal/installer/roothelper"
	"github.com/JadeOpenServices/gjallarOS/internal/rootformat"
)

// formatter runs the root step that formats, checks and opens the root
// container (gjallar-root-format, L212).
type formatter interface {
	Format(context.Context, rootformat.Request) (rootformat.Result, error)
}

type execFormatter struct{}

func (execFormatter) Format(ctx context.Context, req rootformat.Request) (rootformat.Result, error) {
	var result rootformat.Result
	if err := roothelper.Run(ctx, roothelper.Format, req, &result); err != nil {
		return rootformat.Result{}, err
	}
	if err := result.Check(); err != nil {
		return rootformat.Result{}, err
	}
	return result, nil
}

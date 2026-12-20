package course

import (
	"context"

	"github.com/yatori-dev/yatori-xxt/internal/xxtcore/aggregation"
	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

func PullCourseChaptersContext(ctx context.Context, cache *xxtapi.Session, cpi, classID int) (aggregation.ChapterList, bool, error) {
	return aggregation.FetchCourseOutlineContext(ctx, cache, cpi, classID)
}

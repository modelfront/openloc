package preview

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// A deck and an InDesign layout are drawn the same way: read the file into
// shapes within a time cap, then write one page within a byte cap, each
// picture's data in it once as a CSS class.

// maxLayoutPageBytes caps the page one file renders to; a file past it is
// too large to preview. The writers check it as they write, not only between
// slides or spreads, so one heavy slide cannot pass it by much.
var maxLayoutPageBytes = 64 << 20

// maxLayoutReadTime caps how long one file may take to read; a file past it
// is too large to preview.
var maxLayoutReadTime = 30 * time.Second

var errLayoutReadTime = errors.New("preview: the file took too long to read")

// readLayout runs read within maxLayoutReadTime. ok is false when the file
// is too large to preview: read failed with tooLarge, or ran out of time.
func readLayout[T any](ctx context.Context, tooLarge error, read func(context.Context) (T, error)) (v T, ok bool, err error) {
	readCtx, cancel := context.WithTimeoutCause(ctx, maxLayoutReadTime, errLayoutReadTime)
	defer cancel()
	v, err = read(readCtx)
	if errors.Is(err, tooLarge) || (err != nil && errors.Is(context.Cause(readCtx), errLayoutReadTime)) {
		return v, false, nil
	}
	return v, err == nil, err
}

// layoutPage is the page being written.
type layoutPage struct {
	b        strings.Builder
	imageCSS strings.Builder
	// images names each picture's class by its key, so a picture placed
	// many times is in the page once.
	images map[any]string
	// full is set once the page has passed maxLayoutPageBytes; nothing more
	// is written after that.
	full bool
}

// htmlGrowth is how much longer HTML escaping can make text: a quote is
// written as five bytes.
const htmlGrowth = 6

// room reports whether n more bytes keep the page within
// maxLayoutPageBytes. Text is reserved at htmlGrowth times its length,
// before it is escaped.
func (p *layoutPage) room(n int) bool {
	if !p.full && p.b.Len()+p.imageCSS.Len()+n > maxLayoutPageBytes {
		p.full = true
	}
	return !p.full
}

// imageClass is the class that draws a picture, written once per key.
func (p *layoutPage) imageClass(key any, contentType string, data []byte) string {
	if p.images == nil {
		p.images = map[any]string{}
	}
	name, ok := p.images[key]
	if !ok {
		name = "img" + strconv.Itoa(len(p.images))
		p.images[key] = name
		fmt.Fprintf(&p.imageCSS, ".%s{background-image:url(data:%s;base64,%s)}", name, contentType,
			base64.StdEncoding.EncodeToString(data))
	}
	return name
}

// html is the finished page.
func (p *layoutPage) html(style string) string {
	return page(style+p.imageCSS.String(), p.b.String())
}

// Ported from tmux 3.8's image.c and the sixel parts of screen.c and screen-write.c:
//
// Copyright (c) 2007 Nicholas Marriott <nicholas.marriott@gmail.com>
//
// Permission to use, copy, modify, and distribute this software for any
// purpose with or without fee is hereby granted, provided that the above
// copyright notice and this permission notice appear in all copies.
//
// THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES
// WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF
// MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR
// ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES
// WHATSOEVER RESULTING FROM LOSS OF MIND, USE, DATA OR PROFITS, WHETHER
// IN AN ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING
// OUT OF OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.

package vt

import (
	"sync"
	"sync/atomic"
)

// MaxImages is tmux's MAX_IMAGE_COUNT: when the server's images reach it, the oldest is freed.
const MaxImages = 20

// image is a sixel image kept on a screen at a cell, with its size in cells (tmux's struct
// image). Its fields are the screen's, under its pane's lock; gone is set when the store frees
// it for a newer image, from whichever pane's reader stored that one.
type image struct {
	px, py, sx, sy int
	data           *SixelImage
	gone           atomic.Bool
}

// ImageStore holds every pane's images, oldest first, as tmux's all_images: their number and
// (the engine's own cap, K17) their pixels are bounded across the server.
type ImageStore struct {
	mu     sync.Mutex
	all    []*image
	pixels int
}

// NewImageStore returns an empty store.
func NewImageStore() *ImageStore { return &ImageStore{} }

// Len is how many images the store holds.
func (st *ImageStore) Len() int {
	st.mu.Lock()
	defer st.mu.Unlock()
	return len(st.all)
}

func imagePixels(si *SixelImage) int { return si.x * si.y }

// add stores im, freeing the oldest images past the limits.
func (st *ImageStore) add(im *image) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.all = append(st.all, im)
	st.pixels += imagePixels(im.data)
	if len(st.all) == MaxImages {
		st.evict()
	}
	for st.pixels > maxStoredImagesPixels && len(st.all) > 1 {
		st.evict()
	}
}

func (st *ImageStore) evict() {
	old := st.all[0]
	st.all = st.all[1:]
	st.pixels -= imagePixels(old.data)
	old.gone.Store(true)
}

// remove takes im out of the store.
func (st *ImageStore) remove(im *image) {
	st.mu.Lock()
	defer st.mu.Unlock()
	for i, o := range st.all {
		if o == im {
			st.all = append(st.all[:i:i], st.all[i+1:]...)
			st.pixels -= imagePixels(im.data)
			return
		}
	}
}

// replace gives im other data (cut by a scroll).
func (st *ImageStore) replace(im *image, data *SixelImage) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if !im.gone.Load() {
		st.pixels += imagePixels(data) - imagePixels(im.data)
	}
	im.data = data
}

// ImageView is an image on a screen, for the renderer: its cell, its size in cells and its data,
// which does not change.
type ImageView struct {
	X, Y, Sx, Sy int
	Data         *SixelImage
}

// Images returns the images on the screen (not those the alternate screen keeps aside).
func (s *Screen) Images() []ImageView {
	s.pruneImages()
	if len(s.images) == 0 {
		return nil
	}
	out := make([]ImageView, len(s.images))
	for i, im := range s.images {
		out[i] = ImageView{im.px, im.py, im.sx, im.sy, im.data}
	}
	return out
}

// pruneImages drops the images the store has freed.
func (s *Screen) pruneImages() {
	prune := func(list []*image) []*image {
		out := list[:0]
		for _, im := range list {
			if !im.gone.Load() {
				out = append(out, im)
			}
		}
		clear(list[len(out):])
		return out
	}
	s.images = prune(s.images)
	s.savedImages = prune(s.savedImages)
}

// freeImage is image_free.
func (s *Screen) freeImage(im *image) {
	if s.store != nil {
		s.store.remove(im)
	}
}

// freeAllImages is image_free_all: it reports whether there were any.
func (s *Screen) freeAllImages() bool {
	if len(s.images) == 0 {
		return false
	}
	return s.freeAll()
}

func (s *Screen) freeAll() bool {
	s.pruneImages()
	redraw := len(s.images) != 0
	for _, im := range s.images {
		s.freeImage(im)
	}
	clear(s.images)
	s.images = s.images[:0]
	return redraw
}

// FreeImages frees every image of the screen, the alternate screen's saved ones too, and keeps
// no more (its pane is gone or starts again).
func (s *Screen) FreeImages() {
	for _, im := range append(s.images, s.savedImages...) {
		s.freeImage(im)
	}
	s.images, s.savedImages, s.store = nil, nil, nil
}

// in is tmux's u_int arithmetic for image_check_line and image_check_area: py+ny may wrap.
func lineIn(py, ny int, im *image) bool {
	p, n := uint32(py), uint32(ny)
	return p+n > uint32(im.py) && p < uint32(im.py+im.sy)
}

// checkImageLine is image_check_line: images on lines py to py+ny-1 are freed. A client's
// terminal (TerminalImages) frees only those under the cells written or erased (eraseImages).
// It is small enough to be inlined: a screen without images pays only the test.
func (s *Screen) checkImageLine(py, ny int) bool {
	if len(s.images) == 0 || s.TerminalImages {
		return false
	}
	return s.freeImagesOn(py, ny)
}

func (s *Screen) freeImagesOn(py, ny int) bool {
	s.pruneImages()
	redraw := false
	out := s.images[:0]
	for _, im := range s.images {
		if lineIn(py, ny, im) {
			s.freeImage(im)
			redraw = true
			continue
		}
		out = append(out, im)
	}
	clear(s.images[len(out):])
	s.images = out
	return redraw
}

// checkImageArea is image_check_area: images under the nx×ny cells at px, py are freed.
func (s *Screen) checkImageArea(px, py, nx, ny int) bool {
	if len(s.images) == 0 || s.TerminalImages {
		return false
	}
	return s.freeImagesIn(px, py, nx, ny)
}

func (s *Screen) freeImagesIn(px, py, nx, ny int) bool {
	if len(s.images) == 0 {
		return false
	}
	s.pruneImages()
	redraw := false
	out := s.images[:0]
	for _, im := range s.images {
		in := uint32(py) < uint32(im.py+im.sy) && uint32(py)+uint32(ny) > uint32(im.py) &&
			uint32(px) < uint32(im.px+im.sx) && uint32(px)+uint32(nx) > uint32(im.px)
		if in {
			s.freeImage(im)
			redraw = true
			continue
		}
		out = append(out, im)
	}
	clear(s.images[len(out):])
	s.images = out
	return redraw
}

// scrollImagesUp is image_scroll_up: images move up lines; one that leaves the top is freed,
// or cut to what stays.
func (s *Screen) scrollImagesUp(lines int) bool {
	if len(s.images) == 0 {
		return false
	}
	return s.moveImagesUp(lines)
}

func (s *Screen) moveImagesUp(lines int) bool {
	s.pruneImages()
	redraw := false
	out := s.images[:0]
	for _, im := range s.images {
		if im.py >= lines {
			im.py -= lines
			redraw = true
			out = append(out, im)
			continue
		}
		if im.py+im.sy <= lines {
			s.freeImage(im)
			redraw = true
			continue
		}
		sy := im.py + im.sy - lines
		cut := im.data.Scale(0, 0, 0, im.sy-sy, im.sx, sy, true)
		if cut == nil {
			// Not in tmux, whose cut always succeeds: the engine's cap on a scaled image.
			s.freeImage(im)
			redraw = true
			continue
		}
		if s.store != nil {
			s.store.replace(im, cut)
		} else {
			im.data = cut
		}
		im.py = 0
		im.sx, im.sy = cut.SizeInCells()
		redraw = true
		out = append(out, im)
	}
	clear(s.images[len(out):])
	s.images = out
	return redraw
}

// storeImage is image_store: the image is kept at the cursor.
func (s *Screen) storeImage(si *SixelImage) {
	im := &image{px: s.Cx, py: s.Cy, data: si}
	im.sx, im.sy = si.SizeInCells()
	s.images = append(s.images, im)
	s.store.add(im)
}

// sixelImage is screen_write_sixelimage: the image is cut to fit the screen less a line, the
// screen scrolls so it fits from the cursor's line, and the cursor goes to the start of the
// line below it.
func (s *Screen) sixelImage(si *SixelImage, bg Color) {
	if s.TerminalImages {
		// A terminal paints the image over what was there: images it hides are gone.
		w, h := si.SizeInCells()
		out := s.images[:0]
		for _, im := range s.images {
			if im.px >= s.Cx && im.py >= s.Cy && im.px+im.sx <= s.Cx+w && im.py+im.sy <= s.Cy+h {
				s.freeImage(im)
				continue
			}
			out = append(out, im)
		}
		clear(s.images[len(out):])
		s.images = out
		s.storeImage(si)
		return
	}
	sxs, sys := s.SizeX(), s.SizeY()
	cx, cy := s.Cx, s.Cy
	if sys == 1 {
		return
	}
	x, y := si.SizeInCells()
	if x > sxs || y > sys-1 {
		sx := x
		if x > sxs-cx {
			sx = sxs - cx
		}
		sy := min(y, sys-1)
		n := si.Scale(0, 0, 0, y-sy, sx, sy, true)
		if n == nil {
			return
		}
		si = n
		_, y = si.SizeInCells()
	}
	if sy := sys - cy; sy <= y {
		lines := y - sy + 1
		s.scrollImagesUp(lines)
		for range lines {
			s.Grid.ViewScrollRegionUp(0, sys-1, bg)
		}
		if lines > cy {
			s.cursorMove(-1, 0, false)
		} else {
			s.cursorMove(-1, cy-lines, false)
		}
	}
	s.storeImage(si)
	s.cursorMove(0, cy+y, false)
}

// eraseImages takes away, on a client's terminal (TerminalImages), the images under the nx×ny
// cells at px, py that are written or erased.
func (s *Screen) eraseImages(px, py, nx, ny int) {
	if len(s.images) != 0 && s.TerminalImages && nx > 0 && ny > 0 {
		s.freeImagesIn(px, py, nx, ny)
	}
}

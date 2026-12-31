package app

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// Keep presentation timestamps from the decoder, including VFR. Sampling is
// an index for exploration, never the timing of a generation request.
var videoFrameTimestamp = regexp.MustCompile(`pts_time:\s*([0-9.eE+-]+)`)
var videoFrameChange = regexp.MustCompile(`lavfi.scene_score=([0-9.eE+-]+)`)

// Index presentation times once and encode just the requested frames in a
// single pass. Seeking independently for every point used to decode the same
// long source repeatedly and exhaust the observation deadline.
func renderVideoKeyframes(ctx context.Context, original []byte, spans []videoSpan) (map[videoSpan]videoObservation, error) {
	ffmpeg, err := renderFfmpegBinary()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "studio-keyframes-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err = os.WriteFile(filepath.Join(dir, "source"), original, 0600); err != nil {
		return nil, err
	}
	probe := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-threads", "2", "-select_streams", "v:0", "-show_entries", "frame=best_effort_timestamp_time", "-of", "csv=p=0", "source")
	probe.Dir = dir
	raw, err := probe.Output()
	if ctx.Err() != nil {
		return nil, BadAuthRequest("读取原片时间码超时，请分批查看清晰帧")
	}
	if err != nil {
		return nil, BadAuthRequest("无法用 ffprobe 读取原片时间码")
	}
	var times []int64
	var zero float64
	for _, line := range strings.Split(string(raw), "\n") {
		field, _, _ := strings.Cut(strings.TrimSpace(line), ",")
		if field == "" {
			continue
		}
		t, e := strconv.ParseFloat(field, 64)
		if e != nil || math.IsNaN(t) || math.IsInf(t, 0) {
			return nil, BadAuthRequest("原片时间码无效")
		}
		if len(times) == 0 {
			zero = t
		}
		times = append(times, int64(math.Round((t-zero)*1000)))
	}
	if len(times) == 0 || !slices.IsSorted(times) {
		return nil, BadAuthRequest("原片时间码不连续")
	}
	picks := map[int][]videoSpan{}
	var indices []int
	for _, span := range spans {
		next, _ := slices.BinarySearch(times, span.From+1)
		if next < 1 || span.Until != 0 {
			return nil, BadAuthRequest("清晰帧时间无效")
		}
		i := next - 1
		if len(picks[i]) == 0 {
			indices = append(indices, i)
		}
		picks[i] = append(picks[i], span)
	}
	slices.Sort(indices)
	var terms []string
	for _, i := range indices {
		terms = append(terms, fmt.Sprintf("eq(n,%d)", i))
	}
	filter := "setpts=PTS-STARTPTS,select='" + strings.Join(terms, "+") + "',showinfo=checksum=0"
	cmd := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-hide_banner", "-loglevel", "info", "-protocol_whitelist", "file", "-threads", "2", "-filter_threads", "2", "-i", "source", "-map", "0:v:0", "-an", "-sn", "-dn", "-vf", filter, "-fps_mode", "passthrough", "-frames:v", strconv.Itoa(len(indices)), "-threads", "1", "%d.png")
	cmd.Dir = dir
	log, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return nil, BadAuthRequest("批量读取清晰帧超时，请按原时间点分批查看")
	}
	stamps := videoFrameTimestamp.FindAllSubmatch(log, -1)
	if err != nil || len(stamps) != len(indices) {
		return nil, BadAuthRequest("无法取得全部指定清晰帧")
	}
	out := make(map[videoSpan]videoObservation, len(spans))
	for j, i := range indices {
		t, e := strconv.ParseFloat(string(stamps[j][1]), 64)
		if e != nil || math.Abs(t*1000-float64(times[i])) > 1 {
			return nil, BadAuthRequest("清晰帧与原片时间码不一致")
		}
		data, e := os.ReadFile(filepath.Join(dir, fmt.Sprintf("%d.png", j+1)))
		if e != nil {
			return nil, e
		}
		cfg, e := png.DecodeConfig(bytes.NewReader(data))
		if e != nil || int64(cfg.Width)*int64(cfg.Height) > 36_000_000 {
			return nil, BadAuthRequest("画面尺寸无效或过大")
		}
		pic, e := png.Decode(bytes.NewReader(data))
		if e != nil {
			return nil, e
		}
		var encoded bytes.Buffer
		if e = jpeg.Encode(&encoded, pic, &jpeg.Options{Quality: 95}); e != nil {
			return nil, e
		}
		for _, span := range picks[i] {
			out[span] = videoObservation{jpeg: encoded.Bytes(), width: cfg.Width, height: cfg.Height, times: []int64{times[i]}}
		}
	}
	return out, nil
}

func renderVideoObservations(ctx context.Context, original []byte, span videoSpan) ([]videoObservation, error) {
	ffmpeg, err := renderFfmpegBinary()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "studio-observe-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "source"), original, 0600); err != nil {
		return nil, err
	}
	ms := func(n int64) string { return fmt.Sprintf("%.3f", float64(n)/1000) }
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "info", "-protocol_whitelist", "file", "-threads", "2", "-filter_threads", "2",
		"-t", ms(max(span.Until, span.From+1)), "-i", "source", "-map", "0:v:0", "-an", "-sn", "-dn"}
	const cols, rows, tileW, tileH, band = 6, 6, 288, 162, 20
	const pageSize = cols * rows
	if span.Until == 0 {
		// The overview labels are rounded to milliseconds. Use the same clock
		// for lookup or e.g. 4958.333 ms would resolve to the previous shot.
		vf := "setpts=PTS-STARTPTS,select='between(round(t*1000)," + strconv.FormatInt(max(0, span.From-1000), 10) + "," + strconv.FormatInt(span.From, 10) + ")',showinfo"
		args = append(args, "-vf", vf, "-fps_mode", "passthrough", "-threads", "1", "-update", "1", "-y", "1.png")
	} else {
		vf := "setpts=PTS-STARTPTS,select='gte(t," + ms(span.From) + ")*lt(t," + ms(span.Until) + ")*(isnan(prev_selected_t)+gte(t-prev_selected_t,0.499)+gt(scene,0.25)+gte(t," + ms(span.Until-50) + "))',metadata=mode=print:key=lavfi.scene_score,scale=288:162:force_original_aspect_ratio=decrease,pad=288:162:(ow-iw)/2:(oh-ih)/2"
		args = append(args, "-vf", vf, "-fps_mode", "passthrough", "-frames:v", "361", "-threads", "2", "%d.png")
	}
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	cmd.Dir = dir
	var log bytes.Buffer
	cmd.Stderr = &log
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, BadAuthRequest("读取视频画面超时，请缩小总览范围或分批查看原帧")
		}
		return nil, BadAuthRequest("读取视频画面失败，请检查视频是否能解码")
	}
	stamps := videoFrameTimestamp.FindAllSubmatch(log.Bytes(), -1)
	scores := videoFrameChange.FindAllSubmatch(log.Bytes(), -1)
	if len(stamps) == 0 {
		return nil, BadAuthRequest("指定时间未取得有效视频画面，请检查原片时间")
	}
	if span.Until == 0 {
		stamps = stamps[len(stamps)-1:]
	} else if len(stamps) > 360 || len(scores) != len(stamps) {
		return nil, BadAuthRequest("画面变化密集，请减小总览时间范围")
	}
	views := []videoObservation{}
	var sheet *image.RGBA
	var view videoObservation
	for i, stamp := range stamps {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		t, err := strconv.ParseFloat(string(stamp[1]), 64)
		if err != nil {
			return nil, err
		}
		ts := int64(math.Round(t * 1000))
		data, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("%d.png", i+1)))
		if err != nil {
			return nil, BadAuthRequest("视频观察图缺失")
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || int64(cfg.Width)*int64(cfg.Height) > 36_000_000 {
			return nil, BadAuthRequest("画面尺寸无效或过大")
		}
		pic, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		if span.Until != 0 {
			n := i % pageSize
			if n == 0 {
				view = videoObservation{}
				w, h := min(cols, len(stamps)-i)*tileW, ((min(pageSize, len(stamps)-i)+cols-1)/cols)*(tileH+band)
				sheet = image.NewRGBA(image.Rect(0, 0, w, h))
				draw.Draw(sheet, sheet.Bounds(), image.Black, image.Point{}, draw.Src)
			}
			score, _ := strconv.ParseFloat(string(scores[i][1]), 64)
			if score > 0.25 {
				view.cuts = append(view.cuts, ts)
			}
			x, y := n%cols*tileW, n/cols*(tileH+band)
			draw.Draw(sheet, image.Rect(x, y, x+tileW, y+tileH), pic, image.Point{}, draw.Src)
			label := font.Drawer{Dst: sheet, Src: image.NewUniform(color.White), Face: basicfont.Face7x13, Dot: fixed.P(x+5, y+tileH+15)}
			label.DrawString(fmt.Sprintf("%d ms", ts))
			pic = sheet
		}
		view.times = append(view.times, ts)
		if i%pageSize == pageSize-1 || i == len(stamps)-1 {
			var encoded bytes.Buffer
			if err := jpeg.Encode(&encoded, pic, &jpeg.Options{Quality: 95}); err != nil {
				return nil, err
			}
			view.width, view.height, view.jpeg = pic.Bounds().Dx(), pic.Bounds().Dy(), encoded.Bytes()
			views = append(views, view)
		}
	}
	return views, nil
}

package anim

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/nsgo-dev/game/pkg/anim3d"
	"github.com/nsgo-dev/game/pkg/gltf"
	"github.com/nsgo-dev/game/pkg/math3d"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/scene"
)

// Clip edits EditClip makes.
const (
	EditMirror  = "mirror"
	EditReverse = "reverse"
	EditRetime  = "retime"
	EditLoop    = "loop"
	EditJoin    = "join"
)

// EditOptions configures EditClip.
type EditOptions struct {
	// Op is EditMirror, EditReverse, EditRetime, EditLoop or EditJoin.
	Op string
	// Clip names the document's animation to edit.
	Clip   string
	Next   string
	Anchor string
	Match  float64
	// Map maps the humanoid roles to the rig's bone names, pairing the left and right bones a mirror swaps; nil uses VRM 1.0 roles with name inference for missing joints. Bones with no role pair by their names' side markers (Left/Right, _l/_r, .L/.R).
	Map *anim3d.BoneMap
	// FPS is the key rate of the result.
	FPS int
	// Speed scales a retime's playback rate, and Start and End trim it to that span of the source in seconds (End 0: the clip's end).
	Speed, Start, End float64
	// Blend is the duration of a loop seam or the overlap with Next. Zero uses a quarter of the shorter duration.
	Blend float64
}

// MirrorPair is a left bone and the right bone a mirror swaps it with.
type MirrorPair struct {
	Left  string `json:"left"`
	Right string `json:"right"`
}

// EditReport is what EditClip did.
type EditReport struct {
	curvePlayback
	Op             string  `json:"op"`
	Source         string  `json:"source"`
	Next           string  `json:"next,omitempty"`
	Anchor         string  `json:"anchor,omitempty"`
	NextStart      float64 `json:"nextStart,omitempty"`
	Overlap        float64 `json:"overlap,omitempty"`
	SourceDuration float64 `json:"sourceDuration"`
	Duration       float64 `json:"duration"`
	Frames         int     `json:"frames"`
	// Pairs are the bones a mirror swapped.
	Pairs []MirrorPair `json:"pairs,omitempty"`
	// SeamTurn and SeamMove are the largest joint turn in degrees and move in metres between a loop source's last pose and its first, which the loop eases away; Travel is the hips' horizontal travel over the clip, which a loop keeps as root motion.
	SeamTurn float64 `json:"seamTurn,omitempty"`
	SeamMove float64 `json:"seamMove,omitempty"`
	Travel   float64 `json:"travel,omitempty"`
	// Events are the source clip's events the edit carries over, at their new times: a mirror swaps the side they name, a reverse plays them backwards, a retime keeps those in the trimmed span and a loop those within the clip.
	Events []GaitEvent `json:"events,omitempty"`
}

// EditClip returns the named clip of doc mirrored left to right, reversed, retimed, made to loop or joined to a second clip, sampled at FPS as a LINEAR animation whose channels name the document's nodes. A mirror reflects every bone's model-space turn from its rest pose through the YZ plane onto its counterpart, so it takes a rig standing symmetric about X = 0; a loop eases each joint over the last Blend seconds by the difference between the clip's last and first poses, keeping the hips' travel when they move more than a quarter of their height, so the end pose equals the start pose but for that root motion.
func EditClip(doc *gltf.Document, o EditOptions) (scene.GLBNodeAnimation, EditReport, error) {
	rep := EditReport{Op: o.Op, Source: o.Clip}
	var none scene.GLBNodeAnimation
	if o.FPS <= 0 {
		return none, rep, errors.New("clip: fps must be positive")
	}
	ai := slices.IndexFunc(doc.Animations, func(a gltf.Animation) bool { return a.Name == o.Clip })
	if ai < 0 {
		var have []string
		for _, a := range doc.Animations {
			if a.Name != "" && !slices.Contains(have, a.Name) {
				have = append(have, a.Name)
			}
		}
		return none, rep, fmt.Errorf("clip %s: the model has no clip %q (it has %v)", o.Op, o.Clip, have)
	}
	rig, err := anim3d.NewRigAllSkins(doc)
	if err != nil {
		return none, rep, fmt.Errorf("clip %s: %w", o.Op, err)
	}
	player, err := anim3d.NewPlayer(doc)
	if err == nil {
		err = player.Play(ai)
	}
	if err != nil {
		return none, rep, fmt.Errorf("clip %s: %w", o.Op, err)
	}
	player.SetLoop(false)
	srcClip, err := anim3d.ClipFromGLTF(doc, ai)
	if err != nil {
		return none, rep, fmt.Errorf("clip %s: %w", o.Op, err)
	}
	src := player.Duration().Seconds()
	rep.SourceDuration = r6(src)
	rp := newRigPose(rig)
	sample := func(t float64) []math3d.Transform {
		player.Seek(time.Duration(math.Round(min(src, max(0, t)) * float64(time.Second))))
		return slices.Clone(player.LocalTransforms())
	}

	// at maps a time of the result to the source's; event maps a source event's time to the result's, false for an event the edit drops.
	dur, at := src, func(t float64) float64 { return t }
	event := func(t float64) (float64, bool) { return t, t >= -1e-6 && t <= src+1e-6 }
	var joinedEvents []scene.GLBClipEvent
	switch o.Op {
	case EditJoin:
		sample, dur, joinedEvents, err = rp.join(doc, o, src, sample, &rep)
		if err != nil {
			return none, rep, err
		}
	case EditMirror, EditLoop:
	case EditReverse:
		at = func(t float64) float64 { return src - t }
		event = func(t float64) (float64, bool) { return src - t, t >= -1e-6 && t <= src+1e-6 }
	case EditRetime:
		speed, start, end := o.Speed, o.Start, o.End
		if speed == 0 {
			speed = 1
		}
		if end == 0 {
			end = src
		}
		if speed <= 0 || start < 0 || end > src+1e-6 || end <= start {
			return none, rep, fmt.Errorf("clip retime: want speed > 0 and 0 <= start < end <= %.6g, the clip's length; got speed %g, start %g, end %g", src, speed, start, end)
		}
		rep.curvePlayback = curvePlayback{source: o.Clip, start: float32(start), stop: float32(end), speed: float32(speed)}
		dur = (end - start) / speed
		at = func(t float64) float64 { return start + t*speed }
		event = func(t float64) (float64, bool) { return (t - start) / speed, t >= start-1e-6 && t <= end+1e-6 }
	default:
		return none, rep, fmt.Errorf("clip: unknown edit %q (want mirror, reverse, retime, loop or join)", o.Op)
	}
	if dur <= 0 {
		return none, rep, fmt.Errorf("clip %s: %q has no length", o.Op, o.Clip)
	}
	c := sampledClip{times: frameTimes(dur, o.FPS)}
	for _, t := range c.times {
		c.frames = append(c.frames, sample(at(t)))
	}
	rep.Duration, rep.Frames = r6(dur), len(c.times)

	switch o.Op {
	case EditMirror:
		m, err := boneMap(doc, rig, o.Map, "rig")
		if err != nil {
			return none, rep, err
		}
		partner, pairs := mirrorPartners(rig, m)
		rep.Pairs = pairs
		for k, f := range c.frames {
			c.frames[k] = rp.mirror(f, partner)
		}
	case EditLoop:
		blend := o.Blend
		if blend <= 0 {
			blend = dur / 4
		}
		if blend > dur {
			return none, rep, fmt.Errorf("clip loop: -blend %g is longer than the clip's %.6g s", blend, dur)
		}
		hips := -1
		m := o.Map
		if m == nil {
			m = inferredBoneMap(doc, rig)
		}
		if b, ok := m.Bones["Hips"]; ok {
			hips, _ = rig.BoneIndex(b)
		}
		rep.SeamTurn, rep.SeamMove, rep.Travel = rp.loop(c, blend, hips)
	}
	an := rp.animation("", c)
	editMorphs(&an, doc, ai, o, rep, c.times, at)
	for _, ev := range srcClip.Events {
		t, ok := event(float64(ev.Time))
		if !ok {
			continue
		}
		e := scene.GLBClipEvent{Time: float32(r6(min(dur, max(0, t)))), Name: ev.Name, Payload: ev.Payload, Data: ev.Data}
		if o.Op == EditMirror {
			e.Name, e.Payload = mirrorSide(e.Name), mirrorSide(e.Payload)
			if e.Data != nil {
				e.Data = mirrorSideValue(e.Data).(map[string]any)
			}
		}
		an.Events = append(an.Events, e)
	}
	an.Events = append(an.Events, joinedEvents...)
	// Keep source order for simultaneous events, including ties in the overlap.
	slices.SortStableFunc(an.Events, func(a, b scene.GLBClipEvent) int { return cmp.Compare(a.Time, b.Time) })
	for _, e := range an.Events {
		rep.Events = append(rep.Events, GaitEvent{Time: float64(e.Time), Name: e.Name, Payload: e.Payload})
	}
	return an, rep, nil
}

// mirrorSide returns s with every word naming a side swapped for the other, keeping its case: left and right, and a lone l or r, where a word is a run of letters split at a lower-to-upper case change, so hit_left, footL and LeftHand are mirrored but cleft is not.
func mirrorSide(s string) string {
	rs := []rune(s)
	var b strings.Builder
	for i := 0; i < len(rs); {
		if !unicode.IsLetter(rs[i]) {
			b.WriteRune(rs[i])
			i++
			continue
		}
		j := i + 1
		for j < len(rs) && unicode.IsLetter(rs[j]) && !(unicode.IsUpper(rs[j]) && unicode.IsLower(rs[j-1])) {
			j++
		}
		w := string(rs[i:j])
		if o, ok := map[string]string{"left": "right", "right": "left", "l": "r", "r": "l"}[strings.ToLower(w)]; ok {
			switch {
			case w == strings.ToUpper(w):
				o = strings.ToUpper(o)
			case unicode.IsUpper(rs[i]):
				o = strings.ToUpper(o[:1]) + o[1:]
			}
			w = o
		}
		b.WriteString(w)
		i = j
	}
	return b.String()
}

// mirrorSideValue returns a copy of an event's JSON data with mirrorSide applied to every string value in it.
func mirrorSideValue(v any) any {
	switch v := v.(type) {
	case string:
		return mirrorSide(v)
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[k] = mirrorSideValue(x)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = mirrorSideValue(x)
		}
		return out
	}
	return v
}

// mirrorPartners returns each joint's counterpart across the body, itself for a joint on the centre line: the bone the map gives the opposite role for a mapped bone, else the bone whose name swaps its side marker. It also lists the left and right pairs, in rig order of the left bone.
func mirrorPartners(rig *anim3d.Rig, m *anim3d.BoneMap) ([]int, []MirrorPair) {
	n := rig.JointCount()
	partner := make([]int, n)
	for j := range partner {
		partner[j] = j
	}
	paired := make([]bool, n)
	var pairs []MirrorPair
	pair := func(l, r int) {
		if paired[l] || paired[r] || l == r {
			return
		}
		partner[l], partner[r] = r, l
		paired[l], paired[r] = true, true
		pairs = append(pairs, MirrorPair{Left: rig.BoneName(l), Right: rig.BoneName(r)})
	}
	for _, role := range anim3d.HumanoidBones {
		rest, ok := strings.CutPrefix(role, "Left")
		if !ok {
			continue
		}
		lb, lok := m.Bones[role]
		rb, rok := m.Bones["Right"+rest]
		if !lok || !rok {
			continue
		}
		l, _ := rig.BoneIndex(lb)
		r, _ := rig.BoneIndex(rb)
		pair(l, r)
	}
	for _, name := range rigBones(rig) {
		j, _ := rig.BoneIndex(name)
		other, left := mirrorName(name)
		if other == "" || !left {
			continue
		}
		if k, ok := rig.BoneIndex(other); ok {
			pair(j, k)
		}
	}
	slices.SortStableFunc(pairs, func(a, b MirrorPair) int {
		ia, _ := rig.BoneIndex(a.Left)
		ib, _ := rig.BoneIndex(b.Left)
		return ia - ib
	})
	return partner, pairs
}

// mirrorName returns the bone name with its side marker swapped and whether name is the left one, or "" when name has no side marker: Left/Right, left/right or LEFT/RIGHT anywhere in it, or a one-letter l, r, L or R joined by _, ., - or a space at its start or end.
func mirrorName(name string) (string, bool) {
	for _, w := range [][2]string{{"Left", "Right"}, {"left", "right"}, {"LEFT", "RIGHT"}} {
		if strings.Contains(name, w[0]) {
			return strings.Replace(name, w[0], w[1], 1), true
		}
		if strings.Contains(name, w[1]) {
			return strings.Replace(name, w[1], w[0], 1), false
		}
	}
	for _, sep := range []string{"_", ".", "-", " "} {
		for _, s := range [][2]string{{"l", "r"}, {"L", "R"}} {
			switch {
			case strings.HasSuffix(name, sep+s[0]):
				return strings.TrimSuffix(name, s[0]) + s[1], true
			case strings.HasSuffix(name, sep+s[1]):
				return strings.TrimSuffix(name, s[1]) + s[0], false
			case strings.HasPrefix(name, s[0]+sep):
				return s[1] + strings.TrimPrefix(name, s[0]), true
			case strings.HasPrefix(name, s[1]+sep):
				return s[0] + strings.TrimPrefix(name, s[1]), false
			}
		}
	}
	return "", false
}

// mirror returns the pose local reflected through the YZ plane: each joint turns from its rest orientation as its partner's turn reflected, and a joint whose translation moves takes its partner's move reflected.
func (p *rigPose) mirror(local []math3d.Transform, partner []int) []math3d.Transform {
	g := p.globals(local)
	out := slices.Clone(local)
	og := make([]math3d.Transform, len(local))
	reflect := func(q math3d.Quat) math3d.Quat { return math3d.Quat{X: q.X, Y: -q.Y, Z: -q.Z, W: q.W} }
	for _, j := range p.order {
		k := partner[j]
		gp := p.parentG(og, j)
		d := reflect(g[k].Rot.Mul(p.restG[k].Rot.Inverse()))
		out[j].Rot = gp.Rot.Inverse().Mul(d.Mul(p.restG[j].Rot)).Norm()
		out[j].Scale = local[k].Scale
		if !local[j].Pos.ApproxEqual(p.restLocal[j].Pos, 1e-6) || !local[k].Pos.ApproxEqual(p.restLocal[k].Pos, 1e-6) {
			mv := g[k].Pos.Sub(p.restG[k].Pos)
			mv.X = -mv.X
			out[j].Pos = gp.Inverse().TransformPoint(p.restG[j].Pos.Add(mv))
		} else {
			out[j].Pos = p.restLocal[j].Pos
		}
		og[j] = gp.Mul(out[j])
	}
	return out
}

// loop eases the frames of c over the last blend seconds by each joint's difference between its last and first local transforms, so the clip ends where it starts; hips, when not -1 and travelling horizontally more than a quarter of their rest height, keep that travel. It returns the seam it closed, as the largest turn in degrees and move in metres, and the hips' horizontal travel.
func (p *rigPose) loop(c sampledClip, blend float64, hips int) (turn, move, travel float64) {
	first, last := c.frames[0], c.frames[len(c.frames)-1]
	n := len(first)
	rot := make([]math3d.Quat, n)
	pos := make([]math3d.Vec3, n)
	scl := make([]math3d.Vec3, n)
	for j := range n {
		q := first[j].Rot.Mul(last[j].Rot.Inverse()).Norm()
		if q.W < 0 {
			q = math3d.Quat{X: -q.X, Y: -q.Y, Z: -q.Z, W: -q.W}
		}
		rot[j] = q
		pos[j] = first[j].Pos.Sub(last[j].Pos)
		scl[j] = first[j].Scale.Sub(last[j].Scale)
		if j == hips {
			travel = math.Hypot(float64(pos[j].X), float64(pos[j].Z))
			if travel > 0.25*float64(p.restG[j].Pos.Y) {
				pos[j].X, pos[j].Z = 0, 0
			} else {
				travel = 0
			}
		}
		turn = max(turn, 2*math.Acos(math.Min(1, float64(q.W)))*180/math.Pi)
		move = max(move, float64(pos[j].Len()))
	}
	end := c.times[len(c.times)-1]
	for k, t := range c.times {
		s := (t - (end - blend)) / blend
		if s <= 0 {
			continue
		}
		w := float32(s * s * (3 - 2*s))
		f := c.frames[k]
		for j := range f {
			f[j].Rot = math3d.QuatIdentity().Slerp(rot[j], w).Mul(f[j].Rot).Norm()
			f[j].Pos = f[j].Pos.Add(pos[j].Scale(w))
			f[j].Scale = f[j].Scale.Add(scl[j].Scale(w))
		}
	}
	return r6(turn), r6(move), r6(travel)
}

// Compare model-space pose and travel at equal time intervals across the overlap. Remove horizontal offsets once per candidate so differences in stride speed still count.
func (p *rigPose) matchStart(m *anim3d.BoneMap, hips, fps int, blend, limit float64, outgoing, incoming func(float64) []math3d.Transform) float64 {
	var joints []int
	for _, role := range anim3d.HumanoidBones {
		if name := m.Bones[role]; name != "" {
			j, _ := p.rig.BoneIndex(name)
			joints = append(joints, j)
		}
	}
	var ref [5][]math3d.Transform
	step := blend / float64(len(ref)-1)
	for i := range ref {
		ref[i] = p.globals(outgoing(float64(i) * step))
	}
	// Weight rotation by the displacement it would produce a quarter of a hip height away.
	radius := float64(p.restG[hips].Pos.Y) * .25
	best, cost := 0., math.Inf(1)
	for _, at := range frameTimes(limit, fps) {
		var score float64
		var offset math3d.Vec3
		var prev []math3d.Transform
		for i, a := range ref {
			b := p.globals(incoming(at + float64(i)*step))
			if i == 0 {
				offset = a[hips].Pos.Sub(b[hips].Pos)
				offset.Y = 0
			}
			for _, j := range joints {
				d := a[j].Pos.Sub(b[j].Pos).Sub(offset)
				dot := min(1, math.Abs(float64(a[j].Rot.Dot(b[j].Rot))))
				score += float64(d.LenSq()) + 4*radius*radius*(1-dot*dot)
				if i > 0 {
					da := a[j].Pos.Sub(ref[i-1][j].Pos)
					db := b[j].Pos.Sub(prev[j].Pos)
					score += float64(da.Sub(db).LenSq())
				}
			}
			if score >= cost {
				break
			}
			prev = b
		}
		if score < cost {
			best, cost = at, score
		}
	}
	return best
}

// Inspect the poses that survive on either side of the seam. A shared support foot must remain low and nearly stationary in both clips, independently of their horizontal root offsets.
func (p *rigPose) supportAnchor(m *anim3d.BoneMap, hips int, blend float64, outgoing, incoming func(float64) []math3d.Transform) string {
	var feet [2]int
	for i, side := range []string{"Left", "Right"} {
		parent := hips
		for _, part := range []string{"UpperLeg", "LowerLeg", "Foot"} {
			name := m.Bones[side+part]
			j, ok := p.rig.BoneIndex(name)
			if name == "" || !ok || !p.rig.IsDescendant(parent, j) {
				return "hips"
			}
			parent = j
		}
		feet[i] = parent
	}
	if feet[0] == feet[1] {
		return "hips"
	}
	stable := [2]bool{true, true}
	window := min(.08, blend*.5)
	for n, sample := range []func(float64) []math3d.Transform{outgoing, incoming} {
		var start [2]math3d.Vec3
		for k := range 5 {
			t := window * float64(k) / 4
			if n == 1 {
				t = blend - t
			}
			g := p.globals(sample(t))
			for i, j := range feet {
				pos := g[j].Pos
				if k == 0 {
					start[i] = pos
				}
				scale := p.restG[hips].Pos.Y - p.restG[j].Pos.Y
				lift := pos.Y - p.restG[j].Pos.Y
				if scale <= 0 || lift > scale*.035 || lift < -scale*.035 || pos.Sub(start[i]).Len() > scale*.025 {
					stable[i] = false
				}
			}
		}
	}
	if stable[0] == stable[1] {
		return "hips"
	}
	if stable[0] {
		return "left"
	}
	return "right"
}

// Align hips at mid-blend or match a foot at the two boundaries. Translating the root preserves the bone lengths.
func (p *rigPose) join(doc *gltf.Document, o EditOptions, src float64, first func(float64) []math3d.Transform, rep *EditReport) (func(float64) []math3d.Transform, float64, []scene.GLBClipEvent, error) {
	idx := slices.IndexFunc(doc.Animations, func(a gltf.Animation) bool { return a.Name == o.Next })
	if idx < 0 || o.Next == "" {
		return nil, 0, nil, fmt.Errorf("clip join: the model has no clip %q", o.Next)
	}
	second, err := anim3d.NewPlayer(doc)
	if err == nil {
		err = second.Play(idx)
	}
	if err != nil {
		return nil, 0, nil, fmt.Errorf("clip join: %w", err)
	}
	second.SetLoop(false)
	next, err := anim3d.ClipFromGLTF(doc, idx)
	if err != nil {
		return nil, 0, nil, fmt.Errorf("clip join: %w", err)
	}
	length := second.Duration().Seconds()
	limit := min(src, length)
	blend := o.Blend
	if blend == 0 {
		blend = limit * .25
	}
	if !(blend > 0 && blend <= limit) {
		return nil, 0, nil, fmt.Errorf("clip join: overlap must be positive and at most %.6g seconds", limit)
	}
	if blend*float64(o.FPS) < 2-1e-6 {
		return nil, 0, nil, errors.New("clip join: overlap needs at least two frame intervals, increase -blend or -fps")
	}
	m, err := boneMap(doc, p.rig, o.Map, "rig")
	if err != nil {
		return nil, 0, nil, err
	}
	hips, ok := p.rig.BoneIndex(m.Bones["Hips"])
	if !ok || m.Bones["Hips"] == "" {
		return nil, 0, nil, errors.New("clip join: supply a Hips bone with -map to align root motion")
	}
	root := hips
	for p.parents[root] >= 0 {
		root = p.parents[root]
	}
	rep.Next, rep.Overlap = o.Next, r6(blend)
	start := src - blend
	sampleNext := func(t float64) []math3d.Transform {
		second.Seek(time.Duration(math.Round(t * float64(time.Second))))
		return slices.Clone(second.LocalTransforms())
	}
	offset := 0.0
	if o.Match > 0 {
		raw := sampleNext
		offset = p.matchStart(m, hips, o.FPS, blend, min(o.Match, length-blend), func(t float64) []math3d.Transform { return first(start + t) }, raw)
		rep.NextStart = r6(offset)
		length -= offset
		sampleNext = func(t float64) []math3d.Transform { return raw(t + offset) }
	}
	if o.Anchor == "auto" {
		o.Anchor = p.supportAnchor(m, hips, blend, func(t float64) []math3d.Transform { return first(start + t) }, sampleNext)
	}
	anchor := hips
	var swing gaitLeg
	rep.Anchor = "hips"
	if o.Anchor != "" && o.Anchor != "hips" {
		role := map[string]string{"left": "LeftFoot", "right": "RightFoot"}[o.Anchor]
		anchor, ok = p.rig.BoneIndex(m.Bones[role])
		if !ok || role == "" || !p.rig.IsDescendant(hips, anchor) {
			return nil, 0, nil, fmt.Errorf("clip join: -anchor %s needs %s below Hips", o.Anchor, role)
		}
		side := "Left"
		if o.Anchor == "left" {
			side = "Right"
		}
		for _, role := range []string{"UpperLeg", "LowerLeg", "Foot"} {
			if m.Bones[side+role] == "" {
				return nil, 0, nil, fmt.Errorf("clip join: -anchor %s needs %s%s", o.Anchor, side, role)
			}
		}
		swing.upper, _ = p.rig.BoneIndex(m.Bones[side+"UpperLeg"])
		swing.lower, _ = p.rig.BoneIndex(m.Bones[side+"LowerLeg"])
		swing.foot, _ = p.rig.BoneIndex(m.Bones[side+"Foot"])
		if !p.rig.IsDescendant(hips, swing.upper) || !p.rig.IsDescendant(swing.upper, swing.lower) || !p.rig.IsDescendant(swing.lower, swing.foot) {
			return nil, 0, nil, fmt.Errorf("clip join: invalid %s leg chain", side)
		}
		rep.Anchor = o.Anchor
	}
	phase := .5
	if anchor != hips {
		phase = 0
	}
	from := p.globals(first(start + blend*phase))
	to := p.globals(sampleNext(blend * (1 - phase)))
	delta := from[anchor].Pos.Sub(to[anchor].Pos)
	delta.Y = 0
	sample := func(t float64) []math3d.Transform {
		if t <= start {
			return first(t)
		}
		b := sampleNext(min(length, t-start))
		b[root].Pos = b[root].Pos.Add(delta)
		if t >= src {
			return b
		}
		a := first(t)
		u := float32((t - start) / blend)
		w := u * u * (3 - 2*u)
		for j := range a {
			a[j] = a[j].Lerp(b[j], w)
		}
		if anchor != hips {
			// Interpolating local angles moves a planted foot in an arc. Restore its model-space path and orientation without stretching bones.
			target := from[anchor].Lerp(to[anchor], w)
			target.Pos = target.Pos.Add(delta.Scale(w))
			g := p.globals(a)
			a[root].Pos = a[root].Pos.Add(target.Pos.Sub(g[anchor].Pos))
			a[anchor].Rot = p.parentG(g, anchor).Rot.Inverse().Mul(target.Rot).Norm()
			// Let the free foot step into the incoming stance instead of dragging across the floor.
			end := to[swing.foot]
			end.Pos = end.Pos.Add(delta)
			free := from[swing.foot].Lerp(end, w)
			stride := end.Pos.Sub(from[swing.foot].Pos)
			stride.Y = 0
			free.Pos.Y += min(.1*stride.Len(), .08*max(0, p.restG[hips].Pos.Y)) * 4 * w * (1 - w)
			g = p.globals(a)
			thigh, knee, ankle := g[swing.upper], g[swing.lower], g[swing.foot]
			_, _, upper, lower := anim3d.SolveTwoBoneIK(thigh.Pos, knee.Pos, ankle.Pos, free.Pos, knee.Pos)
			a[swing.upper].Rot = p.parentG(g, swing.upper).Rot.Inverse().Mul(upper).Mul(thigh.Rot).Norm()
			g = p.globals(a)
			a[swing.lower].Rot = p.parentG(g, swing.lower).Rot.Inverse().Mul(lower).Mul(upper).Mul(knee.Rot).Norm()
			g = p.globals(a)
			a[swing.foot].Rot = p.parentG(g, swing.foot).Rot.Inverse().Mul(free.Rot).Norm()
		}
		return a
	}
	var events []scene.GLBClipEvent
	for _, ev := range next.Events {
		t := float64(ev.Time) - offset
		if t >= -1e-6 && t <= length+1e-6 {
			events = append(events, scene.GLBClipEvent{Time: float32(r6(start + min(length, max(0, t)))), Name: ev.Name, Payload: ev.Payload, Data: ev.Data})
		}
	}
	return sample, start + length, events, nil
}

// editMorphs samples facial and other shape keys on the same time grid as the bones. An absent join partner contributes the node's default weights.
func editMorphs(out *scene.GLBNodeAnimation, doc *gltf.Document, ai int, o EditOptions, rep EditReport, times []float64, at func(float64) float64) {
	first := &doc.Animations[ai]
	var next *gltf.Animation
	if o.Op == EditJoin {
		idx := slices.IndexFunc(doc.Animations, func(a gltf.Animation) bool { return a.Name == o.Next })
		next = &doc.Animations[idx]
	}
	var nodes []int
	for _, a := range []*gltf.Animation{first, next} {
		if a == nil {
			continue
		}
		for _, ch := range a.Channels {
			if ch.Path == gltf.PathWeights && !slices.Contains(nodes, ch.TargetNode) {
				nodes = append(nodes, ch.TargetNode)
			}
		}
	}
	for _, node := range nodes {
		rest := gltf.ResolveWeights(doc, node)
		width := len(rest)
		if width == 0 {
			continue
		}
		var pairs [][2]int
		if o.Op == EditMirror {
			names := doc.Meshes[doc.Nodes[node].Mesh].MorphTargetNames()
			for i, name := range names {
				if other, left := mirrorName(name); left {
					if j := slices.Index(names, other); j >= 0 && i < width && j < width {
						pairs = append(pairs, [2]int{i, j})
					}
				}
			}
		}
		ch := scene.GLBNodeChannel{Node: node, Path: "weights", Values: make([]float32, 0, width*len(times))}
		var a, b []float32
		for _, t := range times {
			var ok bool
			a, ok = gltf.SampleMorphWeights(*first, node, float32(at(t)), a)
			if !ok {
				a = append(a[:0], rest...)
			}
			if next != nil {
				u := t - (rep.SourceDuration - rep.Overlap)
				if u > 0 {
					b, ok = gltf.SampleMorphWeights(*next, node, float32(u+rep.NextStart), b)
					if !ok {
						b = append(b[:0], rest...)
					}
					w := float32(smoothstep(0, rep.Overlap, u))
					for i := range a {
						a[i] = math3d.Lerp(a[i], b[i], w)
					}
				}
			}
			for _, pair := range pairs {
				i, j := pair[0], pair[1]
				a[i], a[j] = a[j], a[i]
			}
			ch.Values = append(ch.Values, a...)
		}
		if o.Op == EditLoop {
			end := times[len(times)-1]
			blend := o.Blend
			if blend <= 0 {
				blend = end / 4
			}
			for k, t := range times {
				w := float32(smoothstep(end-blend, end, t))
				for j := range width {
					i := k*width + j
					ch.Values[i] = math3d.Lerp(ch.Values[i], ch.Values[j], w)
				}
			}
		}
		out.Channels = append(out.Channels, ch)
	}
}

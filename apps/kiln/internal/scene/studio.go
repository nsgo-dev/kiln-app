package scene

import (
	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/game/pkg/sceneformat"
	"github.com/nsgo-dev/game/pkg/scenemodel"
	"github.com/nsgo-dev/nsgo/core"
)

const (
	defaultAssetSkyKind          = sceneformat.SkyGradient
	defaultAssetAmbientIntensity = float32(0.3)
)

// BuildEnvironment builds a scenemodel.Environment from doc through NSGo Game's
// scenemodel.Build, so every defaulted field (such as ToneMap.Exposure,
// ToneMap.Operator, sky cubemaps and clear colors) matches what a *.scene.yaml
// file produces and cannot drift when upstream adds fields.
func BuildEnvironment(doc *sceneformat.EnvironmentDoc) (scenemodel.Environment, error) {
	b, err := scenemodel.Build(&sceneformat.SceneDoc{
		Version:     sceneformat.CurrentVersion,
		Environment: doc,
	}, scene3d.NewNode(""), nil)
	if err != nil {
		return scenemodel.Environment{}, err
	}
	return b.Environment, nil
}

// DefaultAssetEnvironmentDoc returns the default environment document shared by
// standalone model imports (ImportModelYAML) and source assets loaded via
// kiln.LoadAsset.
func DefaultAssetEnvironmentDoc() *sceneformat.EnvironmentDoc {
	ambient := defaultAssetAmbientIntensity
	return &sceneformat.EnvironmentDoc{
		Sky:              &sceneformat.SkyDoc{Kind: defaultAssetSkyKind},
		AmbientIntensity: &ambient,
	}
}

// DefaultAssetEnvironment builds DefaultAssetEnvironmentDoc through NSGo Game's
// scene builder so non-scene assets share the same environment defaults as
// scene files and imported models.
func DefaultAssetEnvironment() (scenemodel.Environment, error) {
	return BuildEnvironment(DefaultAssetEnvironmentDoc())
}

// ApplyStudioLighting replaces b.Lights with a calibrated three-point lookdev rig (warm key with shadows, cool fill, neutral back rim, at about a quarter of the intensity for a scene drawn all in toon shading) and ensures soft studio ambient fill and backdrop sky when the scene lacks one.
// The returned closure restores b.Lights and b.Environment verbatim.
func ApplyStudioLighting(b *scenemodel.Built) func() {
	if b == nil {
		return func() {}
	}
	origLights := b.Lights
	origEnv := b.Environment

	makeDir := func(name, color string, intensity float32, shadows bool, pitch, yaw float32) *scenemodel.Light {
		n := scene3d.NewNode(name)
		n.SetRotation(math3d.QuatFromEuler(pitch, yaw, 0))
		in := intensity
		return &scenemodel.Light{
			Node:   n,
			Object: name,
			Doc: sceneformat.LightDoc{
				Kind:      sceneformat.LightDirectional,
				Color:     color,
				Intensity: &in,
				Shadows:   shadows,
			},
		}
	}

	// Toon bands map N·L straight to flat colours with no energy-conserving specular to darken them, so a scene drawn all in toon shading takes the rig at about a quarter of the intensity, as kiln import -look toon lights it, and no tone mapping, so its textures keep their painted colours. Kiln's toon materials take the shadow colour's share from the key light alone, so the back rim adds nothing across the front. A scene that also draws PBR surfaces keeps the full rig, which those need.
	toon := allToonShaded(b)
	scale := float32(1)
	if toon {
		scale = 0.27
	}
	b.Lights = []*scenemodel.Light{
		makeDir("_studio_key", "#fff4e6", 2.6*scale, true, -0.65, 0.60),
		makeDir("_studio_fill", "#c8dcff", 0.9*scale, false, -0.35, -0.85),
		makeDir("_studio_rim", "#ffe8d0", 1.3*scale, false, -0.55, 2.75),
	}

	env := origEnv
	if !env.Present && env.ToneMap == (render3d.ToneMapOptions{}) {
		// Hand-built scenes (such as from MergeAssemblyParts or WrapSculptAsScene)
		// start with a zero Environment whose ToneMap.Exposure is 0; seed from
		// NSGo Game's default scene environment so ToneMap and future defaults
		// match a loaded *.scene.yaml.
		if def, err := BuildEnvironment(nil); err == nil {
			env = def
		}
	}
	env.Present = true
	if env.Ambient.Intensity < 0.25 {
		env.Ambient = render3d.AmbientLight{
			Color:     math3d.Vec3{X: 0.92, Y: 0.95, Z: 1.0},
			Intensity: 0.25,
		}
	}
	if env.SkyKind == "" {
		env.SkyKind = sceneformat.SkyColor
		env.SkyColor = math3d.Vec3{X: 0.032, Y: 0.036, Z: 0.044}
		env.SkyClearColor = core.RGB(0x30343c)
	}
	if toon {
		env.ToneMap.Operator = render3d.ToneMapNone
	}
	b.Environment = env

	return func() {
		b.Lights = origLights
		b.Environment = origEnv
	}
}

// allToonShaded reports whether b draws a visible lit part and every visible lit part draws with toon shading; unlit parts take no light and do not count.
func allToonShaded(b *scenemodel.Built) bool {
	any := false
	for _, d := range b.Drawables {
		if d == nil || d.Node == nil || !nodeChainVisible(d.Node) {
			continue
		}
		for _, p := range d.Parts {
			if p.Material.Unlit {
				continue
			}
			if p.Material.Shading != scenemodel.MaterialToon {
				return false
			}
			any = true
		}
	}
	return any
}

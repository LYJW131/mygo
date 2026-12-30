package shader_test

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/gpu/vulkan"
	"github.com/egoist/mygo/internal/shader"
	"github.com/egoist/mygo/internal/shaderir/glsl"
	"github.com/egoist/mygo/internal/shaderir/hlsl"
	"github.com/egoist/mygo/internal/shaderir/interp"
	"github.com/egoist/mygo/internal/shaderir/msl"
	"github.com/egoist/mygo/internal/shaderir/spirv"
)

func TestOutputDitheredCompilesAcrossAllBackends(t *testing.T) {
	const src = `package main

func helper(c vec4) vec4 {
	if outputDithered() {
		return vec4(1, 0, 0, 1)
	}
	return c
}

func Fragment(dst vec4, pos vec2) vec4 {
	return helper(vec4(0, 1, 0, 1) + vec4(0, 0, 0, pos.x*0))
}
`
	ir, err := shader.CompileFragment([]byte(src))
	if err != nil {
		t.Fatalf("CompileFragment: %v", err)
	}

	// 1. GLSL with OutputDithered expression and default false fallback.
	fragP3 := glsl.Fragment(ir, "shaderFragment", glsl.Options{OutputDithered: "(uDisplayP3 != 0)", Instance: shader.InstanceUniform})
	if !strings.Contains(fragP3, "(uDisplayP3 != 0)") {
		t.Fatalf("GLSL Fragment missing OutputDithered expression:\n%s", fragP3)
	}
	fragDefault := glsl.Fragment(ir, "shaderFragment", glsl.Options{Instance: shader.InstanceUniform})
	if strings.Contains(fragDefault, "uDisplayP3") || !strings.Contains(fragDefault, "false") {
		t.Fatalf("GLSL Fragment default should emit false:\n%s", fragDefault)
	}

	// 2. MSL, HLSL, and Vulkan SPIR-V emit false cleanly.
	mslSrc := msl.Fragment(ir, "shaderFragment", shader.InstanceUniform)
	if !strings.Contains(mslSrc, "(false)") {
		t.Fatalf("MSL Fragment missing (false):\n%s", mslSrc)
	}
	hlslSrc := hlsl.Fragment(ir, "shaderFragment", 2, 6, shader.InstanceUniform)
	if !strings.Contains(hlslSrc, "(false)") {
		t.Fatalf("HLSL Fragment missing (false):\n%s", hlslSrc)
	}
	if _, err := spirv.Effect(ir, vulkan.ShaderEffectStub(), spirv.Options{Instance: shader.InstanceUniform}); err != nil {
		t.Fatalf("SPIR-V Effect: %v", err)
	}

	// 3. CPU interpreter compiles and evaluates outputDithered() to false.
	prog, err := interp.New(ir)
	if err != nil {
		t.Fatalf("interp.New: %v", err)
	}
	var words int
	for _, n := range interp.UniformWords(ir) {
		words += n
	}
	in := interp.Inputs{Uniforms: make([]uint32, words)}
	got, ok := prog.Color(&in, [4]float32{0.5, 0.5, 0, 1}, 0, 0)
	if !ok || got != [4]float32{0, 1, 0, 1} {
		t.Fatalf("interp Color = %v (ok=%v), want [0 1 0 1]", got, ok)
	}
}

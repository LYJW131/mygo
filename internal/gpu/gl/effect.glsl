// The head and the tail of an effect's fragment shader (scene.Effect):
// after shader.glsl with EFFECT defined, the head declares what an effect
// reads, the effect's source follows, then the tail, after the line
// "// effect", draws its instances with it.

uniform sampler2D uBackdrop;

// What an effect reads of its instance.
struct Effect {
	vec4 rect;	// x, y, width, height in pixels
	vec4 radii; // top-left, top-right, bottom-right, bottom-left, circular
	vec4 p0, p1, p2, p3, p4;
	vec4 area;	// where the backdrop's area starts in the frame, and its size in texels
	float down; // the size of the squares the backdrop averages
	vec4 transform0, transform1, transform2;
};

vec2 framePoint(Effect e, vec2 q) {
	vec3 h = vec3(dot(e.transform0.xyz, vec3(q, 1.0)), dot(e.transform1.xyz, vec3(q, 1.0)),
				  dot(vec3(e.transform2.xy, 1.0 - 2.0 * e.transform2.z), vec3(q, 1.0)));
	return h.xy / h.z;
}

vec4 backdropAt4(ivec2 p, ivec2 size) { return texelFetch(uBackdrop, clamp(p, ivec2(0), size - 1), 0); }

vec3 backdropAt(ivec2 p, ivec2 size) {
	vec4 c = backdropAt4(p, size);
	return uDisplayP3 != 0 ? p3ToSrgbPremul(c).rgb : c.rgb;
}

// sampleBackdrop returns the backdrop at q, in the frame's pixels,
// premultiplied in canonical sRGB, filtered bilinearly from its texels as
// scene.BackdropImage.Sample does.
vec3 sampleBackdrop(Effect e, vec2 q) {
	q = framePoint(e, q);
	vec2 u = (q - e.area.xy) / e.down - 0.5;
	vec2 f = floor(u);
	vec2 w = u - f;
	ivec2 p = ivec2(f);
	ivec2 size = ivec2(e.area.zw);
	vec4 top = backdropAt4(p, size) * (1.0 - w.x) + backdropAt4(p + ivec2(1, 0), size) * w.x;
	vec4 bot = backdropAt4(p + ivec2(0, 1), size) * (1.0 - w.x) + backdropAt4(p + ivec2(1, 1), size) * w.x;
	vec4 c = top * (1.0 - w.y) + bot * w.y;
	return uDisplayP3 != 0 ? p3ToSrgbPremul(c).rgb : c.rgb;
}

// effect

void main() {
	Frame fr = frameOf();
	vec2 p = vPoint.xy;
	Effect e = Effect(vRect, abs(vRadii), vInner, vColor, vColor2, vBorder, vGrad, vWidths, vParam,
					  vec4(vTransform0, transformedAA()), vec4(vTransform1, clipMode()),
					  vec4(vTransform2, behind(), 0.0));
	// An effect can fill both a rectangle and a mask glyph. Keep one
	// copy of its code and of both coverage grids in every program.
	bool glyph = modeOf() > 0.5;
	vec4 c = effect(p, e);
	float aa = transformedAA();
	float cov = glyph && aa < 0.5 ? 1.0 : localCoverage(p, vRect, glyph ? vec4(0.0) : vRadii, aa, fr);
	if (glyph) {
		cov *= textCoverage(sampleLocal(uMask, textureSize(uMask, 0), vPoint.zw, vWidths, aa).r, unpremul(c), vInner.x, vInner.y, vRadii);
	}
	if (uDisplayP3 != 0) {
		c = srgbToP3Premul(c);
		vec2 dp = vec2(gl_FragCoord.x, uSize.y - gl_FragCoord.y);
		c = dither8(c, e.area.z > 0.0 ? dp.yx + vec2(73.0, 31.0) : dp + vec2(19.0, 47.0));
	}
	fragColor = c * (cov * clipCoverage() * vOpacity);
#ifdef DUAL
	fragAlpha = fragColor.aaaa;
#endif
}

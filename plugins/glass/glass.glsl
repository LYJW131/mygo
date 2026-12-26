// The glass's effect in GLSL (see scene.Effect), as glass.metal is in
// Metal Shading Language and pixels.go draws it on the CPU.

float glassLens(float t, float bezel) {
	if (bezel <= 0.0 || t >= bezel) {
		return 0.0;
	}
	float u = 1.0 - max(t, 0.0) / bezel;
	float v = 1.0 - u * u * u * u;
	float a = sqrt(v * sqrt(v));
	float b = u * u * u;
	float n = sqrt(a * a + b * b);
	float s = b / n;
	float c = a / n;
	float st = s / 1.5;
	float ct = sqrt(1.0 - st * st);
	return (s * ct - c * st) / (c * ct + s * st) / 1.1180340;
}

vec2 glassNormal(vec2 p, vec4 rect, vec4 radii) {
	vec2 h = rect.zw * 0.5;
	vec2 q = p - rect.xy - h;
	float r = q.x < 0.0 ? (q.y < 0.0 ? radii.x : radii.w) : (q.y < 0.0 ? radii.y : radii.z);
	r = min(r * 1.5, min(h.x, h.y));
	vec2 a = abs(q) - (h - r);
	if (a.x > 0.0 || a.y > 0.0) {
		vec2 m = max(a, vec2(0.0));
		return sign(q) * m / sqrt(m.x * m.x + m.y * m.y);
	}
	return a.x > a.y ? vec2(sign(q.x), 0.0) : vec2(0.0, sign(q.y));
}

vec3 glassTone(vec3 c, vec4 tone) {
	float l = 0.2126 * c.r + 0.7152 * c.g + 0.0722 * c.b;
	float t = tone.x + (tone.y - tone.x) * (1.0 - pow(max(1.0 - l, 0.0), tone.z));
	float k = (tone.y - tone.x) * tone.w;
	return clamp(t + (c - l) * k, 0.0, 1.0);
}

float glassDither(vec2 p, Effect e) {
	vec2 px = floor(framePoint(e, p));
	return (fract(52.982919 * fract(dot(px.yx, vec2(0.06711056, 0.00583715)))) - 0.5) * (254.0 / 255.0) / 255.0;
}

vec4 effect(vec2 p, Effect e) {
	float t = max(-sdRoundRect(p, e.rect, e.radii), 0.0);
	float bezel = e.p0.x;
	float rimWidth = e.p0.w;
	vec2 n = vec2(0.0);
	if (t < bezel || t < 3.0 * rimWidth) {
		n = glassNormal(p, e.rect, e.radii);
	}
	vec3 bg;
	if (t < bezel) {
		float disp = e.p0.y * glassLens(t, bezel);
		vec2 q = p - n * disp;
		if (e.p3.w > 0.0) {
			float ca = disp * e.p3.w;
			bg = vec3(
				sampleBackdrop(e, q + n * ca).r,
				sampleBackdrop(e, q).g,
				sampleBackdrop(e, q - n * ca).b
			);
		} else {
			bg = sampleBackdrop(e, q);
		}
	} else {
		bg = sampleBackdrop(e, p);
	}
	vec3 c = glassTone(bg, e.p2);
	c += (e.p1.rgb - c) * e.p1.a;
	if (e.p0.z > 0.0 && t < 3.0 * rimWidth) {
		float r = t / rimWidth;
		float a = e.p0.z * exp(-r * r);
		float spec = abs(n.x * e.p3.x + n.y * e.p3.y);
		if (e.p3.z > 0.5) {
			float hi = pow(spec, 1.4);
			if (e.p2.x >= 0.30) {
				c += (vec3(1.0) - c) * (a * (0.42 + 0.58 * hi));
				float edge = exp(-r * r * 1.8) * (0.06 + 0.10 * (1.0 - hi));
				c *= (1.0 - edge);
			} else {
				c += (vec3(1.0) - c) * (a * (0.30 + 0.70 * hi));
			}
		} else {
			c += (spec - c) * a;
		}
	}
	c = clamp(c + vec3(glassDither(p, e)), 0.0, 1.0);
	return vec4(c, 1.0);
}

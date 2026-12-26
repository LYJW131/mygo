// The glass's effect in HLSL (see scene.Effect), as glass.metal is in
// Metal Shading Language and pixels.go draws it on the CPU.

float glassLens(float t, float bezel) {
	if (bezel <= 0 || t >= bezel) {
		return 0;
	}
	float u = 1 - max(t, 0) / bezel;
	float v = 1 - u * u * u * u;
	float a = sqrt(v * sqrt(v));
	float b = u * u * u;
	float n = sqrt(a * a + b * b);
	float s = b / n;
	float c = a / n;
	float st = s / 1.5;
	float ct = sqrt(1 - st * st);
	return (s * ct - c * st) / (c * ct + s * st) / 1.1180340;
}

float2 glassNormal(float2 p, float4 rect, float4 radii) {
	float2 h = rect.zw * 0.5;
	float2 q = p - rect.xy - h;
	float r = q.x < 0 ? (q.y < 0 ? radii.x : radii.w) : (q.y < 0 ? radii.y : radii.z);
	r = min(r * 1.5, min(h.x, h.y));
	float2 a = abs(q) - (h - r);
	float2 sq = float2(sign(q));
	if (a.x > 0 || a.y > 0) {
		float2 m = max(a, 0);
		return sq * m / sqrt(m.x * m.x + m.y * m.y);
	}
	return a.x > a.y ? float2(sq.x, 0) : float2(0, sq.y);
}

float3 glassTone(float3 c, float4 tone) {
	float l = 0.2126 * c.r + 0.7152 * c.g + 0.0722 * c.b;
	float t = tone.x + (tone.y - tone.x) * (1 - pow(max(1 - l, 0), tone.z));
	float k = (tone.y - tone.x) * tone.w;
	return saturate(t + (c - l) * k);
}

float glassDither(float2 p, Effect e) {
	float2 px = floor(framePoint(e, p));
	return (frac(52.982919 * frac(dot(px.yx, float2(0.06711056, 0.00583715)))) - 0.5) * (254.0 / 255.0) / 255.0;
}

float4 effect(float2 p, Effect e) {
	float t = max(-sdRoundRect(p, e.rect, e.radii), 0);
	float bezel = e.p0.x;
	float rimWidth = e.p0.w;
	float2 n = float2(0, 0);
	if (t < bezel || t < 3 * rimWidth) {
		n = glassNormal(p, e.rect, e.radii);
	}
	float3 bg;
	if (t < bezel) {
		float disp = e.p0.y * glassLens(t, bezel);
		float2 q = p - n * disp;
		if (e.p3.w > 0) {
			float ca = disp * e.p3.w;
			bg = float3(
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
	float3 c = glassTone(bg, e.p2);
	c += (e.p1.rgb - c) * e.p1.a;
	if (e.p0.z > 0 && t < 3 * rimWidth) {
		float r = t / rimWidth;
		float a = e.p0.z * exp(-r * r);
		float spec = abs(n.x * e.p3.x + n.y * e.p3.y);
		if (e.p3.z > 0.5) {
			float hi = pow(spec, 1.4);
			if (e.p2.x >= 0.30) {
				c += (1.0 - c) * (a * (0.42 + 0.58 * hi));
				float edge = exp(-r * r * 1.8) * (0.06 + 0.10 * (1.0 - hi));
				c *= (1.0 - edge);
			} else {
				c += (1.0 - c) * (a * (0.30 + 0.70 * hi));
			}
		} else {
			c += (spec - c) * a;
		}
	}
	c = saturate(c + glassDither(p, e));
	return float4(c, 1);
}

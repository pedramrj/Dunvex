// Country flags (flag-icons 4:3, MIT: web/public/flags/LICENSE). A server's
// country comes from where its address is (the panel's offline geodata), so a
// new server shows its flag by itself.
import { cx, regionName } from "../lib/format";
import { useI18n } from "../lib/i18n";

/** The two-letter codes there is a flag for (web/public/flags). */
const HAVE = new Set("ad ae af ag ai al am ao aq ar as at au aw ax az ba bb bd be bf bg bh bi bj bl bm bn bo bq br bs bt bv bw by bz ca cc cd cf cg ch ci ck cl cm cn co cp cr cu cv cw cx cy cz de dg dj dk dm do dz ec ee eg eh er es et eu fi fj fk fm fo fr ga gb gd ge gf gg gh gi gl gm gn gp gq gr gs gt gu gw gy hk hm hn hr ht hu ic id ie il im in io iq ir is it je jm jo jp ke kg kh ki km kn kp kr kw ky kz la lb lc li lk lr ls lt lu lv ly ma mc md me mf mg mh mk ml mm mn mo mp mq mr ms mt mu mv mw mx my mz na nc ne nf ng ni nl no np nr nu nz om pa pc pe pf pg ph pk pl pm pn pr ps pt pw py qa re ro rs ru rw sa sb sc sd se sg sh si sj sk sl sm sn so sr ss st sv sx sy sz tc td tf tg th tj tk tl tm tn to tr tt tv tw tz ua ug um un us uy uz va vc ve vg vi vn vu wf ws xk xx ye yt za zm zw".split(" "));

/** A country's flag, sized to the text beside it; nothing when the country is not known. */
export function Flag({ cc, className }: { cc?: string | null; className?: string }) {
  const { lang } = useI18n();
  const code = cc?.toLowerCase();
  if (!code || !HAVE.has(code)) return null;
  const name = regionName(code, lang);
  return <img src={`flags/${code}.svg`} alt={name} title={name} className={cx("flag", className)} width={16} height={12} loading="lazy" decoding="async" draggable={false} />;
}

const LEAD = /^([\u{1F1E6}-\u{1F1FF}])([\u{1F1E6}-\u{1F1FF}])\s*/u;

/** A config name as the apps show it, its leading flag drawn as an image (Windows has no flag emoji). */
export function FlagName({ name }: { name: string }) {
  const m = LEAD.exec(name);
  if (!m) return <>{name}</>;
  const cc = String.fromCharCode(65 + m[1].codePointAt(0)! - 0x1f1e6, 65 + m[2].codePointAt(0)! - 0x1f1e6);
  return <><Flag cc={cc} />{name.slice(m[0].length)}</>;
}

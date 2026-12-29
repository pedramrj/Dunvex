// Russian: the panel's texts. Each file holds the texts of the English file
// of the same name (web/src/lib/i18n-<name>.ts, main-* for i18n.tsx).
// Not yet checked by a native speaker: see docs/LANGUAGES.md.
import type { Dict } from "../../lib/i18n";
import analytics from "./analytics";
import clock from "./clock";
import domains from "./domains";
import entries from "./entries";
import errors from "./errors";
import events from "./events";
import lines from "./lines";
import migrate from "./migrate";
import money from "./money";
import notify from "./notify";
import passkeys from "./passkeys";
import privacy from "./privacy";
import regions from "./regions";
import report from "./report";
import safety from "./safety";
import sales from "./sales";
import scene from "./scene";
import shutdown from "./shutdown";
import world from "./world";
import main1 from "./main-1";
import main2 from "./main-2";
import main3 from "./main-3";
import main4 from "./main-4";
import main5 from "./main-5";
import main6 from "./main-6";

const ru: Dict = {
  ...analytics,
  ...clock,
  ...domains,
  ...entries,
  ...errors,
  ...events,
  ...lines,
  ...migrate,
  ...money,
  ...notify,
  ...passkeys,
  ...privacy,
  ...regions,
  ...report,
  ...safety,
  ...sales,
  ...scene,
  ...shutdown,
  ...world,
  ...main1,
  ...main2,
  ...main3,
  ...main4,
  ...main5,
  ...main6,
};

export default ru;
export { default as forms } from "./forms";

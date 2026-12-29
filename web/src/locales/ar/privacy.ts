import type { Dict } from "../../lib/i18n";

export default {
  pvTitle: "الخصوصية: القرار لك",
  pvAsk_ovpn6: "خطوط OpenVPN لديك ({names}) تترك IPv6 يمرّ خارج VPN: الجهاز الذي لديه IPv6 يفتح مواقع IPv6 بعنوانه هو. هل يبقى IPv6 داخل VPN من الآن فصاعدًا؟ الملفات التي لدى المستخدمين تظل تعمل؛ فقط الموجّه أو جهاز Linux الذي أُطفئ فيه IPv6 لن يستطيع الاتصال.",
  pvYes_ovpn6: "أبقِه داخل VPN",
  pvNo_ovpn6: "اتركه كما هو",
} satisfies Partial<Dict>;

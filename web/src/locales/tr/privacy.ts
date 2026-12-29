import type { Dict } from "../../lib/i18n";

export default {
  pvTitle: "Gizlilik: karar sizin",
  pvAsk_ovpn6: "OpenVPN hatlarınız ({names}) IPv6'yı VPN'in dışına bırakıyor: IPv6'sı olan bir cihaz IPv6 sitelerini kendi adresiyle açar. Bundan sonra IPv6 VPN'in içinde kalsın mı? Kullanıcılarınızdaki dosyalar çalışmaya devam eder; yalnızca IPv6'sı kapalı bir yönlendirici veya Linux cihazı artık bağlanamaz.",
  pvYes_ovpn6: "İçeride kalsın",
  pvNo_ovpn6: "Olduğu gibi kalsın",
  pvHostHint: "Burada bir ad olduğu sürece internet sağlayıcısı, cihazların bağlanırken bu adı sorduğunu görür. Sunucunun IP adresiyle hiçbir ad sorulmaz, ama adres her değiştiğinde kullanıcılara yeni yapılandırma gerekir.",
  pvAsk_cdnseal: "{names} önündeki CDN, içinden geçeni okuyabilir: kimin bağlandığını, nereye bağlandığını ve kendisi HTTPS olmayan her şeyi. Yanlarına CDN'ye de kapalı bir hat eklensin mi? Yalnızca onu açan uygulamalara verilir (v2rayNG, v2rayN, Happ, Hiddify 5.6 ve üstü), kullanıcılar onu bir sonraki abonelik güncellemesinde alır, şimdiki hatlar olduğu gibi kalır.",
  pvYes_cdnseal: "Eklensin",
  pvNo_cdnseal: "Hayır, bunlar yeterli",
  pvCdnReads: "Bu hattın önünde bir CDN varsa, CDN'nin kendisi onu okuyabilir: kimin bağlandığını, nereye bağlandığını ve kendisi HTTPS olmayan her şeyi. VLESS Encryption · XHTTP · TLS hattı CDN'ye de kapalıdır.",
  pvCdnReadsPage: "CDN'nin kendisi şunları okuyabilir: {names}. Yani kimin bağlandığını, nereye bağlandığını ve kendisi HTTPS olmayan her şeyi. VLESS Encryption ve VMess hatları, abonelik bağlantısı aynı CDN'den geçmediği sürece ona kapalıdır.",
  pvSosSeal: "🔒 işaretli hatlar",
  pvSosSealV: "bu aktarıcı onları okuyamaz",
  pvSosOpen: "Diğer hatlar",
  pvSosOpenV: "bu aktarıcı onları okuyabilir",
  pvSosWhen: "Kullanıcılar 🔒 işaretli hatları, bu aktarıcı ve yurt dışındaki sunucu güncel sürümü çalıştırınca alır.",
  pvSosPack: "Acil durum paketini daha önce kaydedenlerin onu yeniden indirmesi gerekir.",
} satisfies Partial<Dict>;

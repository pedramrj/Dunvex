import type { Dict } from "../../lib/i18n";

export default {
  pvTitle: "Gizlilik: karar sizin",
  pvAsk_ovpn6: "OpenVPN hatlarınız ({names}) IPv6'yı VPN'in dışına bırakıyor: IPv6'sı olan bir cihaz IPv6 sitelerini kendi adresiyle açar. Bundan sonra IPv6 VPN'in içinde kalsın mı? Kullanıcılarınızdaki dosyalar çalışmaya devam eder; yalnızca IPv6'sı kapalı bir yönlendirici veya Linux cihazı artık bağlanamaz.",
  pvYes_ovpn6: "İçeride kalsın",
  pvNo_ovpn6: "Olduğu gibi kalsın",
} satisfies Partial<Dict>;

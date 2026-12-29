import type { Dict } from "../../lib/i18n";

export default {
  pvTitle: "隐私：由您决定",
  pvAsk_ovpn6: "您的 OpenVPN 线路（{names}）会让 IPv6 绕过 VPN：有 IPv6 的设备会用自己的地址打开 IPv6 网站。从现在起让 IPv6 也留在 VPN 内吗？用户手中的文件仍可使用；只有关闭了 IPv6 的路由器或 Linux 设备将无法连接。",
  pvYes_ovpn6: "留在 VPN 内",
  pvNo_ovpn6: "保持不变",
} satisfies Partial<Dict>;

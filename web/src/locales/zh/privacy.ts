import type { Dict } from "../../lib/i18n";

export default {
  pvTitle: "隐私：由您决定",
  pvAsk_ovpn6: "您的 OpenVPN 线路（{names}）会让 IPv6 绕过 VPN：有 IPv6 的设备会用自己的地址打开 IPv6 网站。从现在起让 IPv6 也留在 VPN 内吗？用户手中的文件仍可使用；只有关闭了 IPv6 的路由器或 Linux 设备将无法连接。",
  pvYes_ovpn6: "留在 VPN 内",
  pvNo_ovpn6: "保持不变",
  pvHostHint: "这里填写名称时，网络运营商能看到设备在连接时查询该名称。填写服务器 IP 则不会查询任何名称，但地址每次变化后，用户都需要新的配置。",
} satisfies Partial<Dict>;

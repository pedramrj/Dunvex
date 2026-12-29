import type { Dict } from "../../lib/i18n";

export default {
  pvTitle: "隐私：由您决定",
  pvAsk_ovpn6: "您的 OpenVPN 线路（{names}）会让 IPv6 绕过 VPN：有 IPv6 的设备会用自己的地址打开 IPv6 网站。从现在起让 IPv6 也留在 VPN 内吗？用户手中的文件仍可使用；只有关闭了 IPv6 的路由器或 Linux 设备将无法连接。",
  pvYes_ovpn6: "留在 VPN 内",
  pvNo_ovpn6: "保持不变",
  pvHostHint: "这里填写名称时，网络运营商能看到设备在连接时查询该名称。填写服务器 IP 则不会查询任何名称，但地址每次变化后，用户都需要新的配置。",
  pvAsk_cdnseal: "{names} 前面的 CDN 能读到经过它的内容：谁在连接、连到哪里，以及所有本身不是 HTTPS 的内容。要在旁边加一条对 CDN 也封闭的线路吗？它只提供给能打开它的应用（v2rayNG、v2rayN、Happ、Hiddify 5.6 或更新版本），用户下次更新订阅时会得到它，现有线路保持不变。",
  pvYes_cdnseal: "添加",
  pvNo_cdnseal: "不用，这些足够了",
  pvCdnReads: "前面有 CDN 时，CDN 本身能读到这条线路：谁在连接、连到哪里，以及所有本身不是 HTTPS 的内容。VLESS Encryption · XHTTP · TLS 对 CDN 也是封闭的。",
  pvCdnReadsPage: "CDN 本身能读到这些线路：{names}。也就是谁在连接、连到哪里，以及所有本身不是 HTTPS 的内容。只要订阅链接不经过同一个 CDN，VLESS Encryption 和 VMess 线路对它就是封闭的。",
  pvSosSeal: "带 🔒 的线路",
  pvSosSealV: "此中转无法读取",
  pvSosOpen: "其他线路",
  pvSosOpenV: "此中转可以读取",
  pvSosWhen: "此中转和境外服务器都运行当前版本后，用户就会得到带 🔒 的线路。",
  pvSosPack: "以前保存过应急包的用户需要重新下载一次。",
} satisfies Partial<Dict>;

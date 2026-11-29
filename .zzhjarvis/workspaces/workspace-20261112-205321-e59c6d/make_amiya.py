# -*- coding: utf-8 -*-
"""Generate amiya.html in the workspace root."""

HTML = """<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Amiya · 阿米娅 — 明日方舟</title>
<style>
  html {
    background: #ffffff;
  }
  body {
    background: #ffffff;
    color: #000000;
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto,
                 "Helvetica Neue", Arial, "PingFang SC", "Hiragino Sans GB",
                 "Microsoft YaHei", sans-serif;
    max-width: 800px;
    margin: 0 auto;
    padding: 32px 20px 48px;
    line-height: 1.7;
    font-size: 16px;
  }
  h1, h2, h3 {
    color: #000000;
    line-height: 1.35;
  }
  h1 {
    font-size: 1.9rem;
    margin: 0 0 4px;
    letter-spacing: 0.02em;
  }
  .subtitle {
    margin: 0 0 28px;
    font-size: 0.95rem;
    color: #333333;
  }
  h2 {
    font-size: 1.25rem;
    margin: 32px 0 12px;
    padding-bottom: 6px;
    border-bottom: 1px solid #eeeeee;
  }
  p {
    margin: 0 0 14px;
  }
  dl {
    margin: 0;
    padding: 0;
  }
  dt {
    font-weight: 600;
    margin-top: 12px;
  }
  dd {
    margin: 2px 0 0 0;
    padding-left: 0;
  }
  table {
    border-collapse: collapse;
    width: 100%;
    margin: 0;
  }
  th, td {
    text-align: left;
    vertical-align: top;
    padding: 8px 10px;
    border-bottom: 1px solid #eeeeee;
  }
  th {
    width: 34%;
    font-weight: 600;
    white-space: nowrap;
  }
  ul {
    margin: 0 0 14px;
    padding-left: 1.3em;
  }
  li {
    margin-bottom: 6px;
  }
  a {
    color: #000000;
    text-decoration: underline;
    text-underline-offset: 2px;
  }
  a:hover {
    text-decoration: none;
  }
  footer {
    margin-top: 44px;
    padding-top: 18px;
    border-top: 1px solid #eeeeee;
  }
  footer h2 {
    border-bottom: none;
    margin-top: 0;
    padding-bottom: 0;
  }
  .note {
    font-size: 0.85rem;
    color: #444444;
    margin-top: 14px;
  }
</style>
</head>
<body>

<h1>阿米娅 (Amiya)</h1>
<p class="subtitle">《明日方舟》Arknights · 罗德岛公开领袖</p>

<h2>基本设定</h2>
<table>
  <tbody>
    <tr>
      <th scope="row">种族 (Race)</th>
      <td>卡特斯 (Cautus)</td>
    </tr>
    <tr>
      <th scope="row">职业 (Class)</th>
      <td>术师 (Caster)；另有近卫 (Guard) 形态</td>
    </tr>
    <tr>
      <th scope="row">所属组织 (Affiliation)</th>
      <td>罗德岛 (Rhodes Island)，公开领袖 / CEO</td>
    </tr>
    <tr>
      <th scope="row">CV</th>
      <td>日语 — 黑泽朋友 (Tomoyo Kurosawa)；中文 — 陶典</td>
    </tr>
  </tbody>
</table>

<h2>人物介绍</h2>
<p>
  阿米娅是《明日方舟》的核心角色之一，也是罗德岛的公开领袖。她是一名年幼的感染者，
  在矿石病与歧视蔓延的泰拉大陆上，代表罗德岛对外发声，为感染者争取被当作“人”来对待的权利。
  作为游戏的图标与看板角色，她的形象几乎等同于这部作品本身。
</p>
<p>
  在行动层面，她与被称为“博士”的战术指挥官并肩作战：博士负责战场上的判断与调度，
  阿米娅则作为术师亲自投入战斗，同时承担组织层面的决策与对外交涉。
  她性格温和、待人真诚，但在必须坚持的原则面前又异常坚定，这种柔和与决绝并存的气质，
  正是她最打动人的地方。
</p>
<p>
  她身上背负着远超年龄的责任——罗德岛的存续、感染者的未来，以及许多无法回避的抉择。
  设定中值得注意的细节包括她手上那枚戒指，以及她性格与力量中隐约可见的双重性：
  既有少女的善良与犹豫，也有作为领袖必须展现的冷静与锋芒。
</p>

<footer>
  <h2>参考来源 / Sources</h2>
  <ul>
    <li><a href="https://prts.wiki/w/阿米娅" target="_blank" rel="noopener">PRTS 明日方舟中文 Wiki — 阿米娅</a></li>
    <li><a href="https://arknights.fandom.com/wiki/Amiya" target="_blank" rel="noopener">Arknights Terra Wiki — Amiya</a></li>
    <li><a href="https://ak.hypergryph.com/" target="_blank" rel="noopener">明日方舟官方网站</a></li>
    <li><a href="https://zh.moegirl.org.cn/阿米娅" target="_blank" rel="noopener">萌娘百科 — 阿米娅</a></li>
  </ul>
  <p class="note">注：本环境 web_search 不可用（缺少 API Key），以上为可核验的参考页面链接，具体设定请以官方与 Wiki 页面为准。</p>
</footer>

</body>
</html>
"""

with open("amiya.html", "w", encoding="utf-8", newline="\n") as f:
    f.write(HTML)

print("wrote amiya.html (%d bytes)" % len(HTML.encode("utf-8")))

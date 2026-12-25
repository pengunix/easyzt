package com.easyzt.android.ui.screens

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.easyzt.android.core.VpnUiSnapshot
import com.easyzt.android.ui.theme.SuccessGreen
import com.easyzt.android.ui.theme.WarningAmber

@Composable
fun PeersScreen(snapshot: VpnUiSnapshot) {
    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = 16.dp),
        contentPadding = PaddingValues(vertical = 14.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp)
    ) {
        item {
            Text(
                "实时节点 Peers (${snapshot.peers.size})",
                fontSize = 18.sp,
                fontWeight = FontWeight.Bold
            )
        }
        if (snapshot.peers.isEmpty()) {
            item {
                Card(
                    modifier = Modifier.fillMaxWidth(),
                    colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)
                ) {
                    Text(
                        text = if (snapshot.nativeLoaded) {
                            "暂无在线对等节点。启动 VPN 并完成网络授权后将显示 P2P 直连/中继状态。"
                        } else {
                            "当前未打包 libeasytier_android_jni.so，运行 scripts/build-android-jni.sh 编译原生库后可展示实时 Peer 信息。"
                        },
                        fontSize = 12.sp,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(20.dp)
                    )
                }
            }
        } else {
            items(snapshot.peers) { peer ->
                val isDirect = peer.connectionType == "DIRECT"
                Card(
                    modifier = Modifier.fillMaxWidth(),
                    colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(14.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text(peer.hostname, fontWeight = FontWeight.SemiBold)
                            Text(
                                peer.virtualIp,
                                fontFamily = FontFamily.Monospace,
                                fontSize = 12.sp,
                                color = MaterialTheme.colorScheme.secondary
                            )
                            Text(
                                "NAT: ${peer.natType} · 延迟: ${if (peer.latencyMs > 0) String.format("%.1f ms", peer.latencyMs) else "—"}",
                                fontSize = 11.sp,
                                color = MaterialTheme.colorScheme.onSurfaceVariant
                            )
                        }
                        Surface(
                            color = (if (isDirect) SuccessGreen else WarningAmber).copy(alpha = 0.16f),
                            shape = MaterialTheme.shapes.small
                        ) {
                            Text(
                                peer.connectionType,
                                color = if (isDirect) SuccessGreen else WarningAmber,
                                fontSize = 11.sp,
                                modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp)
                            )
                        }
                    }
                }
            }
        }
    }
}

package com.easyzt.android.ui.screens

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.easyzt.android.core.VpnUiSnapshot
import com.easyzt.android.ui.theme.DangerRed
import com.easyzt.android.ui.theme.SuccessGreen

@Composable
fun SettingsScreen(
    snapshot: VpnUiSnapshot,
    onSaveControllerUrl: (String) -> Unit,
    onTestConnection: (String) -> Unit,
    onImportProfileUrl: (String) -> Unit,
    onPickProfileFile: () -> Unit
) {
    var ctrlUrl by remember(snapshot.controllerUrl) { mutableStateOf(snapshot.controllerUrl) }
    var profileUrl by remember { mutableStateOf("") }

    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = 16.dp),
        contentPadding = PaddingValues(vertical = 14.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp)
    ) {
        item {
            Card(
                modifier = Modifier.fillMaxWidth(),
                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)
            ) {
                Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("自托管控制器 Controller", fontWeight = FontWeight.Bold, fontSize = 15.sp)
                    OutlinedTextField(
                        value = ctrlUrl,
                        onValueChange = { ctrlUrl = it },
                        label = { Text("Controller URL") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth()
                    )
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Button(onClick = { onSaveControllerUrl(ctrlUrl.trim()) }) {
                            Text("保存地址")
                        }
                        OutlinedButton(onClick = { onTestConnection(ctrlUrl.trim()) }) {
                            Text("测试连接")
                        }
                    }
                    if (snapshot.controllerId.isNotBlank()) {
                        Text(
                            "ID: ${snapshot.controllerId} (${snapshot.controllerName})",
                            fontFamily = FontFamily.Monospace,
                            fontSize = 11.sp,
                            color = MaterialTheme.colorScheme.onSurfaceVariant
                        )
                    }
                }
            }
        }

        item {
            Card(
                modifier = Modifier.fillMaxWidth(),
                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)
            ) {
                Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("导入控制器 Profile（替代 Planet 文件）", fontWeight = FontWeight.Bold, fontSize = 15.sp)
                    OutlinedTextField(
                        value = profileUrl,
                        onValueChange = { profileUrl = it },
                        label = { Text("Profile JSON URL") },
                        placeholder = { Text("http://server/api/v1/controller/profile") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth()
                    )
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Button(onClick = {
                            if (profileUrl.isNotBlank()) onImportProfileUrl(profileUrl.trim())
                        }) { Text("从 URL 导入") }
                        OutlinedButton(onClick = onPickProfileFile) {
                            Text("选择本地文件")
                        }
                    }
                }
            }
        }

        item {
            Card(
                modifier = Modifier.fillMaxWidth(),
                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface)
            ) {
                Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text("EasyTier 原生引擎 (JNI)", fontWeight = FontWeight.Bold, fontSize = 15.sp)
                    Text(
                        text = if (snapshot.nativeLoaded) {
                            "libeasytier_android_jni.so 已加载就绪"
                        } else {
                            "未加载: ${snapshot.nativeLoadError ?: "缺少 .so 库"}"
                        },
                        color = if (snapshot.nativeLoaded) SuccessGreen else DangerRed,
                        fontSize = 12.sp
                    )
                }
            }
        }

        item {
            Text("运行日志", fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
        }
        items(snapshot.logs.reversed().take(40)) { line ->
            Text(
                line,
                fontFamily = FontFamily.Monospace,
                fontSize = 10.5.sp,
                color = MaterialTheme.colorScheme.onSurfaceVariant
            )
        }
    }
}

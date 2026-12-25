package com.easyzt.android.vpn

import android.content.Intent
import android.net.VpnService
import android.os.Build
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService

class EasyZtTileService : TileService() {

    override fun onStartListening() {
        super.onStartListening()
        updateTile()
    }

    override fun onClick() {
        super.onClick()
        val running = VpnStateRepository.state.value.vpnRunning
        if (running) {
            val intent = Intent(this, EasyZtVpnService::class.java).setAction(EasyZtVpnService.ACTION_STOP)
            startService(intent)
        } else {
            val prepared = VpnService.prepare(this)
            if (prepared != null) {
                prepared.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                startActivityAndCollapse(prepared)
                return
            }
            val intent = Intent(this, EasyZtVpnService::class.java).setAction(EasyZtVpnService.ACTION_START)
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                startForegroundService(intent)
            } else {
                startService(intent)
            }
        }
        updateTile()
    }

    private fun updateTile() {
        val tile = qsTile ?: return
        val running = VpnStateRepository.state.value.vpnRunning
        tile.state = if (running) Tile.STATE_ACTIVE else Tile.STATE_INACTIVE
        tile.label = if (running) "EasyZT 已连接" else "EasyZT VPN"
        tile.updateTile()
    }
}

package com.example.broken

import org.springframework.web.bind.annotation.GetMapping
import org.springframework.web.bind.annotation.RestController

@RestController
class BrokenController {
    @GetMapping("/tags")
    fun tags(): Map<String, Int,> = mapOf()
}

annotation class Marker(val groups: Array<String> = [])

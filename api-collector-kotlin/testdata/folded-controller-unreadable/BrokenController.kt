package com.example.broken

import org.springframework.web.bind.annotation.RequestMapping
import org.springframework.web.bind.annotation.RestController

@RestController
@RequestMapping("/broken")
class BrokenController {
    fun ping() = 1
    println("not a member")
}

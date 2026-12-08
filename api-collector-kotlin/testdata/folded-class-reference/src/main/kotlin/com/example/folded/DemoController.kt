package com.example.folded

import org.springframework.web.bind.annotation.GetMapping
import org.springframework.web.bind.annotation.PostMapping
import org.springframework.web.bind.annotation.RequestBody
import org.springframework.web.bind.annotation.RequestMapping
import org.springframework.web.bind.annotation.RequestParam
import org.springframework.web.bind.annotation.RestController

/** Says hello. */
@RestController
@RequestMapping("/demo")
class DemoController {
    /** Greets someone. */
    @GetMapping("/hello")
    fun hello(@RequestParam("name") name: String): Greeting = Greeting("$GREETING $name")

    /** Echoes a greeting. */
    @PostMapping("/echo")
    fun echo(@RequestBody greeting: Greeting): Greeting = greeting

    companion object {
        const val GREETING = "hello"
    }
}

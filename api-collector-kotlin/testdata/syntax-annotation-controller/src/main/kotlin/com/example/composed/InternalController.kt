package com.example.composed

import org.springframework.core.annotation.AliasFor
import org.springframework.web.bind.annotation.CrossOrigin
import org.springframework.web.bind.annotation.RequestMapping
import org.springframework.web.bind.annotation.RestController

/** Marks the controllers of the internal API. */
@RestController
@CrossOrigin(origins = ["*"])
@RequestMapping
annotation class InternalController(
    @get:AliasFor(annotation = RequestMapping::class)
    val value: Array<String> = [],
)
